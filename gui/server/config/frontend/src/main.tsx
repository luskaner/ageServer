import React from 'react'
import ReactDOM from 'react-dom/client'
// The kit's tokens must be imported before the Mantine styles, which is the
// order the old <link> in index.html produced. Notifications styles must come
// after core styles (see https://mantine.dev/getting-started/).
import '@ageserver/ui/style.css'
import '@mantine/core/styles.css'
import '@mantine/notifications/styles.css'
import { Root } from '@ageserver/ui'
import { ConfigService, SystemService } from '../bindings/changeme'
import App from './App'
import { setAvailableGames } from './types'

// Defined once, at module level: the kit's effect lists the accessor in its
// dependencies, and a new lambda per render would register its listeners again.
const getAccentColour = () => SystemService.AccentColour()

async function bootstrap() {
  // The game catalog lives in Go (common/game) and is shared with the launcher
  // window. It has to be in place before the first render: fieldLabel and
  // humanMessage translate Games.age2.Hosts.0 synchronously and would otherwise
  // print the identifiers instead of the game names.
  try {
    const games = await ConfigService.Games()
    setAvailableGames(
      (games ?? []).map((game) => ({ id: game.id, name: game.name, code: game.code })),
    )
  } catch (error) {
    // Without the catalog the editor still works; its labels keep the keys.
    console.error('Could not load the game catalog', error)
  }

  ReactDOM.createRoot(document.getElementById('root') as HTMLElement).render(
    <React.StrictMode>
      <Root getAccentColour={getAccentColour}>
        <App />
      </Root>
    </React.StrictMode>,
  )
}

void bootstrap()
