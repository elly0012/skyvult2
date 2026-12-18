import { Music } from 'lucide-react'
import { sound } from './manager'
import { useSound } from './useSound'

/** Compact background-music switch for the header and sidebar. Its click is the gesture that unlocks audio. */
export function MusicToggle({ withLabel = false }: { withLabel?: boolean }) {
  const { settings, musicPlaying } = useSound()
  if (!sound.supported) return null
  const on = settings.music.on && !settings.muted
  return (
    <button type="button" className={`music-btn ${on ? 'is-on' : ''} ${withLabel ? 'music-btn--wide' : ''}`}
      aria-pressed={on} aria-label="Background music" title={on ? (musicPlaying ? 'Music on' : 'Music on · plays on the game screen') : 'Music off'}
      data-sound="none" data-playing={musicPlaying ? '1' : '0'} onClick={() => sound.toggleMusic()}>
      <Music size={18} aria-hidden="true" />
      {withLabel && <span>{on ? 'Music on' : 'Music off'}</span>}
    </button>
  )
}
