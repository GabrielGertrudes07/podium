import { iniciarAnimacoes } from "@/lib/motion";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App } from "./App";
import { applyTheme, readTheme } from "./lib/theme";
import "./styles/index.css";

applyTheme(readTheme()); // antes do primeiro paint, sem flash de tema
iniciarAnimacoes();
createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
