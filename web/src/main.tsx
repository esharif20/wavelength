import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "./index.css";
import { App } from "./App";
import { SessionProvider } from "./lib/session";
import { defaultAuth } from "./lib/auth";
import { firestoreSource } from "./lib/feed";

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <SessionProvider auth={defaultAuth()} live={firestoreSource}>
      <App />
    </SessionProvider>
  </StrictMode>,
);
