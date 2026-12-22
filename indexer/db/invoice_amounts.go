package db

import (
	"errors"
	"fmt"
	"math/big"
)

// MaxInvoiceAmount is the largest token amount an invoice may carry: the
// maximum signed 128-bit integer (2^127 - 1), the widest value a Soroban token
// contract can represent. The same bound is enforced in the database by
// migration 024.
var MaxInvoiceAmount = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 127), big.NewInt(1))

// ErrInvalidInvoiceAmount is returned when an invoice amount is not a whole,
// non-negative number within the representable token range.
var ErrInvalidInvoiceAmount = errors.New("invalid invoice amount")

// ParseInvoiceAmount parses a decimal integer string and checks it is within
// [0, MaxInvoiceAmount]. The field name is only used in the error message.
func ParseInvoiceAmount(field, value string) (*big.Int, error) {
	n, ok := new(big.Int).SetString(value, 10)
	if !ok {
		return nil, fmt.Errorf("%w: %s %q is not a whole number", ErrInvalidInvoiceAmount, field, value)
	}
	if n.Sign() < 0 {
		return nil, fmt.Errorf("%w: %s must not be negative", ErrInvalidInvoiceAmount, field)
	}
	if n.Cmp(MaxInvoiceAmount) > 0 {
		return nil, fmt.Errorf("%w: %s exceeds the maximum token amount", ErrInvalidInvoiceAmount, field)
	}
	return n, nil
}

// ValidateInvoiceAmounts checks an invoice's face value and funded amount
// before they are written: each must be a whole number in
// [0, MaxInvoiceAmount], and the funded amount may not exceed the face value.
// It mirrors the database CHECK constraints so a bad value is rejected with a
// descriptive error rather than a bare constraint violation.
func ValidateInvoiceAmounts(faceValue, fundedAmount string) error {
	face, err := ParseInvoiceAmount("face_value", faceValue)
	if err != nil {
		return err
	}
	funded, err := ParseInvoiceAmount("funded_amount", fundedAmount)
	if err != nil {
		return err
	}
	if funded.Cmp(face) > 0 {
		return fmt.Errorf("%w: funded_amount exceeds face_value", ErrInvalidInvoiceAmount)
	}
	return nil
}
