import React from 'react'
import ReactDOM from 'react-dom/client'
// The kit's tokens must come before the Mantine styles, the order the old
// <link> in index.html produced. Notifications styles come after core styles.
import '@ageserver/ui/style.css'
import '@mantine/core/styles.css'
import '@mantine/notifications/styles.css'
import './launcher.css'
import { Root } from '@ageserver/ui'
import { SystemService } from '../bindings/github.com/luskaner/ageServer/gui/launcher'
import App from './App'

// Defined once, at module level: the kit lists the accessor in the dependencies
// of its effect, and a new lambda per render would register its listeners again.
const getAccentColour = () => SystemService.AccentColour()

ReactDOM.createRoot(document.getElementById('root') as HTMLElement).render(
  <React.StrictMode>
    <Root getAccentColour={getAccentColour}>
      <App />
    </Root>
  </React.StrictMode>,
)
