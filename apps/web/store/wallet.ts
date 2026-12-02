import { create } from "zustand";
import { persist } from "zustand/middleware";

/** Every role the app can act as. Single source of truth for the role union. */
export const ROLES = ["issuer", "buyer", "lp"] as const;
export type Role = (typeof ROLES)[number];

/** Narrows an untrusted value (a `<select>` value, persisted storage) to a Role. */
export function isRole(value: unknown): value is Role {
  return (
    typeof value === "string" && (ROLES as readonly string[]).includes(value)
  );
}

interface WalletState {
  address: string | null;
  connected: boolean;
  network: string | null;
  token: string | null;
  role: Role;
  connect: (address: string, network: string) => void;
  disconnect: () => void;
  setAddress: (address: string | null) => void;
  setNetwork: (network: string | null) => void;
  setToken: (token: string | null) => void;
  setRole: (role: Role) => void;
}

export const useWalletStore = create<WalletState>()(
  persist(
    (set) => ({
      address: null,
      connected: false,
      network: null,
      token: null,
      role: "issuer",
      connect: (address, network) => set({ address, connected: true, network }),
      disconnect: () =>
        set({
          address: null,
          connected: false,
          network: null,
          token: null,
          role: "issuer",
        }),
      setAddress: (address) => set({ address, connected: !!address }),
      setNetwork: (network) => set({ network }),
      setToken: (token) => set({ token }),
      setRole: (role) => set({ role }),
    }),
    {
      name: "wallet-storage",
      partialize: (state) => ({
        role: state.role,
      }),
      // A browser reload does not prove that Freighter is still connected.
      // Restore preferences only, and discard legacy persisted session fields so
      // consumers never query with an address while the UI is disconnected.
      merge: (persistedState, currentState) => {
        const persistedRole = (persistedState as { role?: unknown } | undefined)
          ?.role;

        return {
          ...currentState,
          address: null,
          connected: false,
          network: null,
          token: null,
          // localStorage is untrusted: only restore a value inside the role union.
          role: isRole(persistedRole) ? persistedRole : currentState.role,
        };
      },
    },
  ),
);
