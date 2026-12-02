import { GoogleAuthProvider, getAuth, onAuthStateChanged, signInWithPopup, signOut } from "firebase/auth";
import { config } from "./config";
import { firebaseApp } from "./feed";

export interface AuthUser {
  uid: string;
  email?: string;
}

/** Seam between the app and Firebase Auth so tests and AUTH_MODE=dev need no Firebase. */
export interface AuthAdapter {
  onChange(cb: (u: AuthUser | null) => void): () => void;
  signIn(): Promise<void>;
  signOut(): Promise<void>;
  /** Fresh ID token (Firebase refreshes it as needed); undefined in dev mode. */
  idToken(): Promise<string | undefined>;
}

export const devAuth: AuthAdapter = {
  onChange(cb) {
    cb({ uid: config.devUser, email: `${config.devUser}@dev.local` });
    return () => {};
  },
  async signIn() {},
  async signOut() {},
  async idToken() {
    return undefined;
  },
};

export function firebaseAuth(): AuthAdapter {
  const auth = getAuth(firebaseApp());
  return {
    onChange: (cb) =>
      onAuthStateChanged(auth, (u) => cb(u ? { uid: u.uid, email: u.email ?? undefined } : null)),
    async signIn() {
      await signInWithPopup(auth, new GoogleAuthProvider());
    },
    async signOut() {
      await signOut(auth);
    },
    idToken: async () => (auth.currentUser ? auth.currentUser.getIdToken() : undefined),
  };
}

export function defaultAuth(): AuthAdapter {
  return config.authMode === "firebase" ? firebaseAuth() : devAuth;
}
