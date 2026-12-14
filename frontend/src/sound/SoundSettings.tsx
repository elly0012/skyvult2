import { Bell, Music, Smile, Volume2, VolumeX, Zap } from 'lucide-react'
import type { Bus } from './manager'
import { sound } from './manager'
import { useSound } from './useSound'

const ROWS: { bus: Bus; label: string; hint: string; icon: typeof Zap }[] = [
  { bus: 'sfx', label: 'Sound effects', hint: 'Taps, picks, results, points', icon: Zap },
  { bus: 'notifications', label: 'Notifications', hint: 'New messages', icon: Bell },
  { bus: 'stickers', label: 'Sticker sounds', hint: 'Reactions in rooms', icon: Smile },
  { bus: 'music', label: 'Background music', hint: 'Night Glide, soft and low', icon: Music },
]

/** Sound section for Profile (and the sound lab). Saved on this device. */
export function SoundSettings() {
  const s = useSound()
  const { settings } = s
  const off = !settings.enabled

  return (
    <section className="glass panel sound-settings" aria-labelledby="sound-title">
      <header className="sound-settings__head">
        <h3 id="sound-title"><Volume2 size={16} /> Sound</h3>
        {sound.supported && <Toggle label="Sound" checked={settings.enabled} onChange={on => s.setEnabled(on)} />}
      </header>
      {!sound.supported ? (
        <p className="muted small">This browser can't play app sounds. Everything else works as usual.</p>
      ) : off ? (
        <>
          <p className="muted small">Sound effects are off. Turn Sound on to hear picks, results and reactions.</p>
          <BusRow row={ROWS[3]} />
        </>
      ) : (
        <>
          <div className="sound-row">
            <span className="sound-row__label"><Volume2 size={15} /> <span>Master volume</span></span>
            <Slider label="Master volume" value={settings.master} disabled={settings.muted} onChange={v => s.setVolume('master', v)} />
          </div>
          {ROWS.filter(r => r.bus !== 'music').map(r => <BusRow key={r.bus} row={r} />)}
          <BusRow row={ROWS[3]} />
          <button className="btn-ghost" data-sound="none" onClick={() => (settings.muted ? s.unmute() : s.mute())}>
            {settings.muted ? <><Volume2 size={15} /> Unmute all</> : <><VolumeX size={15} /> Mute all</>}
          </button>
        </>
      )}
    </section>
  )
}

/** One bus: label, volume and on/off. Music has its own row so it works with sound effects off. */
function BusRow({ row: r }: { row: (typeof ROWS)[number] }) {
  const s = useSound()
  const { settings } = s
  return (
    <div className={`sound-row ${settings[r.bus].on ? '' : 'is-off'}`}>
      <span className="sound-row__label">
        <r.icon size={15} />
        <span><span>{r.label}</span><span className="muted small">{r.hint}</span></span>
      </span>
      <Slider label={`${r.label} volume`} value={settings[r.bus].volume} disabled={!settings[r.bus].on || settings.muted}
        onChange={v => s.setVolume(r.bus, v)} />
      <Toggle label={r.label} checked={settings[r.bus].on} onChange={on => s.setBus(r.bus, { on })} />
    </div>
  )
}

export function Toggle({ label, checked, disabled, onChange }: { label: string; checked: boolean; disabled?: boolean; onChange: (on: boolean) => void }) {
  return (
    <button role="switch" aria-checked={checked} aria-label={label} data-sound="none" disabled={disabled}
      className={`switch ${checked ? 'is-on' : ''}`} onClick={() => onChange(!checked)}>
      <span className="switch__knob" />
    </button>
  )
}

function Slider({ label, value, disabled, onChange }: { label: string; value: number; disabled?: boolean; onChange: (v: number) => void }) {
  return (
    <input className="slider" type="range" min={0} max={100} step={1} aria-label={label} disabled={disabled}
      value={Math.round(value * 100)} style={{ ['--v' as string]: `${Math.round(value * 100)}%` }}
      onChange={e => onChange(Number(e.target.value) / 100)} />
  )
}
