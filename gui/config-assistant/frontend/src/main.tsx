import React from "react";
import ReactDOM from "react-dom/client";
// The kit's tokens must come before the Mantine styles, as in the other windows.
import "@ageserver/ui/style.css";
import "@mantine/core/styles.css";
import "@mantine/notifications/styles.css";
import "./wizard.css";
import { Root } from "@ageserver/ui";
import { SystemService } from "../bindings/github.com/luskaner/ageServer/gui/config-assistant";
import App from "./App";

// Defined once, at module level: the kit lists the accessor in the dependencies
// of its effect, and a new lambda per render would register its listeners again.
const getAccentColour = () => SystemService.AccentColour();

ReactDOM.createRoot(document.getElementById("root") as HTMLElement).render(
  <React.StrictMode>
    <Root getAccentColour={getAccentColour}>
      <App />
    </Root>
  </React.StrictMode>,
);
