package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5/middleware"
)

// maxBufferedErrorBody bounds how much of an error response is held back so
// the request id can be added. Larger bodies are streamed through unchanged.
const maxBufferedErrorBody = 1 << 20

// ErrorRequestIDMiddleware makes every error response (status >= 400) carry
// the request id that AccessLogMiddleware and RecoveryMiddleware log (#1255).
//
//   - JSON object bodies get a "request_id" member unless they already have one.
//   - Plain-text and empty bodies are rewritten into the ErrorEnvelope only for
//     clients that send "Accept: application/json"; other clients keep the
//     historical text body so existing consumers do not break.
//   - The X-Request-Id header is always present on error responses.
//
// It must run after chi's RequestID middleware and outside RecoveryMiddleware,
// so a recovered panic goes through it too.
func ErrorRequestIDMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ew := &errorRequestIDWriter{ResponseWriter: w, req: r}
			next.ServeHTTP(ew, r)
			ew.finish()
		})
	}
}

type errorRequestIDWriter struct {
	http.ResponseWriter
	req         *http.Request
	status      int
	wroteHeader bool
	capturing   bool
	buf         bytes.Buffer
}

func (e *errorRequestIDWriter) Unwrap() http.ResponseWriter { return e.ResponseWriter }

func (e *errorRequestIDWriter) WriteHeader(code int) {
	if e.wroteHeader {
		return
	}
	e.wroteHeader = true
	e.status = code
	if code >= 400 && e.req.Method != http.MethodHead {
		e.capturing = true
		return
	}
	e.ResponseWriter.WriteHeader(code)
}

func (e *errorRequestIDWriter) Write(b []byte) (int, error) {
	if !e.wroteHeader {
		e.WriteHeader(http.StatusOK)
	}
	if !e.capturing {
		return e.ResponseWriter.Write(b)
	}
	if e.buf.Len()+len(b) > maxBufferedErrorBody {
		e.flushCaptured(e.buf.Bytes())
		e.capturing = false
		return e.ResponseWriter.Write(b)
	}
	return e.buf.Write(b)
}

func (e *errorRequestIDWriter) Flush() {
	if !e.capturing {
		if f, ok := e.ResponseWriter.(http.Flusher); ok {
			f.Flush()
		}
	}
}

// flushCaptured sends the held status and body unchanged.
func (e *errorRequestIDWriter) flushCaptured(body []byte) {
	e.ResponseWriter.WriteHeader(e.status)
	if len(body) > 0 {
		_, _ = e.ResponseWriter.Write(body)
	}
}

func (e *errorRequestIDWriter) finish() {
	if !e.capturing {
		return
	}
	e.capturing = false
	reqID := middleware.GetReqID(e.req.Context())
	if reqID == "" {
		reqID = "unknown"
	}
	h := e.Header()
	h.Set("X-Request-Id", reqID)
	body := e.buf.Bytes()
	contentType := strings.ToLower(h.Get("Content-Type"))

	var out []byte
	switch {
	case strings.HasPrefix(contentType, "application/json"):
		out = withRequestID(body, reqID)
	case wantsJSON(e.req) && (len(body) == 0 || strings.HasPrefix(contentType, "text/plain")):
		out = envelopeBody(e.status, string(bytes.TrimSpace(body)), reqID)
		h.Set("Content-Type", "application/json")
	}
	if out == nil {
		e.flushCaptured(body)
		return
	}
	h.Del("Content-Length")
	e.flushCaptured(out)
}

func wantsJSON(r *http.Request) bool {
	return strings.Contains(strings.ToLower(r.Header.Get("Accept")), "application/json")
}

// withRequestID adds request_id to a JSON object body. Bodies that are not a
// JSON object, or that already name a request id, are returned unchanged.
func withRequestID(body []byte, reqID string) []byte {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(body, &obj); err != nil || obj == nil {
		return body
	}
	if v, ok := obj["request_id"]; ok && string(v) != `""` && string(v) != "null" {
		return body
	}
	id, _ := json.Marshal(reqID)
	// Splice the member in textually so the handler's own formatting and key
	// order are kept; the body was verified above to be one JSON object.
	trimmed := bytes.TrimRight(body, " \t\r\n")
	end := len(trimmed) - 1
	if end < 0 || trimmed[end] != '}' {
		return body
	}
	prefix := bytes.TrimRight(trimmed[:end], " \t\r\n")
	sep := ","
	if len(prefix) > 0 && prefix[len(prefix)-1] == '{' {
		sep = ""
	}
	var out bytes.Buffer
	out.Write(prefix)
	out.WriteString(sep + `"request_id":`)
	out.Write(id)
	out.WriteString("}")
	out.Write(body[len(trimmed):])
	return out.Bytes()
}
func envelopeBody(status int, message, reqID string) []byte {
	if message == "" {
		message = http.StatusText(status)
	}
	out, err := json.Marshal(ErrorEnvelope{
		Version:   "1.0",
		Code:      strings.ToUpper(strings.ReplaceAll(http.StatusText(status), " ", "_")),
		Message:   message,
		RequestID: reqID,
	})
	if err != nil {
		return nil
	}
	return out
}
