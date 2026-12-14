import { ChevronRight } from 'lucide-react'
import type { SoroFamAsset } from '../assets'
import { Art } from '../components/Art'

import type { Room } from '../api'
import { fmt } from '../hooks'
import { sound } from '../sound/manager'

const roomArt: Record<string, SoroFamAsset> = { demo: 'rooms-solo', calm: 'rooms-group', storm: 'play-lightning', cup: 'rooms-host' }

interface Props {
  rooms: Room[]
  currentId: string
  onPick: (room: Room) => void
}

export function Rooms({ rooms, currentId, onPick }: Props) {
  return (
    <div className="screen">
      <h2 className="screen__title">Rooms</h2>
      <ul className="cards">
        {rooms.map(r => (
          <li key={r.id}>
            <button className={`glass room ${r.id === currentId ? 'room--active' : ''}`} data-sound="none"
              onClick={() => { if (r.id !== currentId) sound.play('host'); onPick(r) }}>
              <span className="room__icon"><Art name={roomArt[r.id] ?? 'rooms-group'} size={34} /></span>
              <span className="room__body">
                <span className="row__title">{r.name}</span>
                <span className="muted small">{r.chartName}</span>
                <span className="room__meta small">
                  <span><Art name="currency-spark-mini" size={14} /> <span className="num">{fmt(r.stake)}</span> pts</span>
                  <span>{r.participants} playing</span>
                  <span>{r.roundsPerSession} rounds</span>
                </span>
              </span>
              <ChevronRight size={18} className="muted" />
            </button>
          </li>
        ))}
      </ul>
    </div>
  )
}
