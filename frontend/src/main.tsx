import '@fontsource-variable/inter/opsz.css'
import './designx/designx.css'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { App } from './App'
import './styles.css'
import './stickers/stickers.css'
import './sound/sound.css'
import './responsive.css'
import './viewport'
import { installTapSounds } from './sound/cues'

installTapSounds()

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
