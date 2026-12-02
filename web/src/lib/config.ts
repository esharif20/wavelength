const env = import.meta.env;

export const config = {
  apiUrl: (env.VITE_API_URL as string | undefined) ?? "http://localhost:8000",
  briefingWs: (env.VITE_BRIEFING_WS as string | undefined) ?? "ws://localhost:8004/ws",
  authMode: ((env.VITE_AUTH_MODE as string | undefined) ?? "dev") as "dev" | "firebase",
  devUser: (env.VITE_DEV_USER as string | undefined) ?? "dev-user",
  firestoreEmulator: env.VITE_FIRESTORE_EMULATOR_HOST as string | undefined,
  projectId: (env.VITE_GOOGLE_CLOUD_PROJECT as string | undefined) ?? "wavelength-local",
  firebaseApiKey: (env.VITE_FIREBASE_API_KEY as string | undefined) ?? "",
  firebaseAuthDomain: (env.VITE_FIREBASE_AUTH_DOMAIN as string | undefined) ?? "",
};
