import React from "react";
import ReactDOM from "react-dom/client";
import "@ageserver/ui/style.css";
import "@mantine/core/styles.css";
import "@mantine/notifications/styles.css";
import { Root } from "@ageserver/ui";
import { SystemService } from "../bindings/github.com/luskaner/ageServer/gui/battle-server-manager/config";
import App from "./App";
import "./config.css";

// Defined once, at module level: the kit's effect lists the accessor in its
// dependencies, and a new lambda per render would register its listeners again.
const getAccentColour = () => SystemService.AccentColour();

ReactDOM.createRoot(document.getElementById("root") as HTMLElement).render(
  <React.StrictMode>
    <Root getAccentColour={getAccentColour}>
      <App />
    </Root>
  </React.StrictMode>,
);
