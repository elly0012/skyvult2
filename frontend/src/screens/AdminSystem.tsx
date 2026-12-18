import { CircleAlert, CircleCheck, RotateCcw } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { api, type MetricPoint, type SystemHealth } from '../api'
import { useAsync } from '../hooks'
import { Bars, Section, Tiles } from './AdminInsights'
import './insights.css'

// Admin → System: is the server healthy, and how has it been over the last hour or day?
// The server's watchdog sends a Telegram alert past the same lines shown here; an outside
// check (GitHub Actions, every 5 minutes) alerts if the site stops answering at all.

const num = (n: number) => n.toLocaleString()
const bytes = (n: number) => (n >= 2 ** 30 ? `${(n / 2 ** 30).toFixed(1)} GB` : n >= 2 ** 20 ? `${Math.round(n / 2 ** 20)} MB` : `${Math.round(n / 1024)} KB`)
const clock = (ms: number) => new Date(ms).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit', timeZone: 'UTC' })
const span = (sec: number) => {
  const d = Math.floor(sec / 86_400), h = Math.floor((sec % 86_400) / 3600), m = Math.floor((sec % 3600) / 60)
  return d ? `${d} d ${h} h` : h ? `${h} h ${m} min` : `${m} min`
}
const ago = (ms: number) => `${span(Math.max(0, ms) / 1000)} ago`

type Range = 'hour' | 'day'

/** What needs a look right now, using the watchdog's own lines. */
function attention(s: SystemHealth): string[] {
  const t = s.thresholds, out: string[] = []
  const diskUsed = s.host.diskTotal ? 100 - (s.host.diskFree / s.host.diskTotal) * 100 : 0
  if (diskUsed >= t.diskUsedPct) out.push(`Disk ${Math.round(diskUsed)}% full`)
  if (s.host.memTotal && (s.host.memAvailable / s.host.memTotal) * 100 < t.memoryAvailablePct) out.push('Memory low')
  const last5 = s.lastHour.slice(-5)
  const e5 = last5.reduce((a, p) => a + p.errors5xx, 0)
  if (e5 >= t.errors5xxIn5Min) out.push(`${e5} server errors in 5 min`)
  const upHours = (s.now - s.startedAt) / 3_600_000
  if (upHours > t.backupHours && (!s.backups.at || s.now - s.backups.at > t.backupHours * 3_600_000)) out.push(`No backup in ${t.backupHours} h`)
  return out
}

export function SystemDashboard() {
  const { data: s, error, reload } = useAsync(() => api.getSystem(), [])
  const [range, setRange] = useState<Range>('hour')
  const latest = useRef(reload)
  useEffect(() => { latest.current = reload })
  useEffect(() => {
    const id = setInterval(() => latest.current(), 15_000)
    return () => clearInterval(id)
  }, [])

  if (error) return <p className="glass panel error">Couldn't load the server's health: {error} <button className="link" onClick={reload}>Try again</button></p>
  if (!s) return <p className="muted">Loading…</p>

  const issues = attention(s)
  const points = range === 'hour' ? s.lastHour : s.lastDay
  const totals = points.reduce((a, p) => ({ req: a.req + p.requests, e5: a.e5 + p.errors5xx, lim: a.lim + p.limited }), { req: 0, e5: 0, lim: 0 })
  const diskUsed = s.host.diskTotal ? Math.round(100 - (s.host.diskFree / s.host.diskTotal) * 100) : 0
  const memUsed = s.host.memTotal ? Math.round(100 - (s.host.memAvailable / s.host.memTotal) * 100) : 0

  return (
    <div className="ins">
      <div className={`glass panel sys__status ${issues.length ? 'sys__status--warn' : ''}`} role="status">
        {issues.length ? <CircleAlert size={22} /> : <CircleCheck size={22} />}
        <div>
          <strong>{issues.length ? 'Needs a look' : 'All healthy'}</strong>
          <div className="small muted">{issues.length ? issues.join(' · ') : 'Disk, memory, errors and backups are inside their alert lines.'}</div>
        </div>
        <button className="link small" onClick={reload} title="Refreshes every 15 seconds"><RotateCcw size={14} /> {clock(s.now)} GMT</button>
      </div>

      <Section title="Right now">
        <Tiles tiles={[
          ['Players online', num(s.live.online), `${num(s.live.sockets)} live connections`],
          ['App running for', span((s.now - s.startedAt) / 1000), s.release ? `release ${s.release}` : undefined],
          ['CPU load', s.host.load1.toFixed(2), `${s.host.cpus} cores · 5-min ${s.host.load5.toFixed(2)}`],
          ['Memory used', `${memUsed}%`, `${bytes(s.host.memAvailable)} free of ${bytes(s.host.memTotal)}`],
          ['Disk used', `${diskUsed}%`, `${bytes(s.host.diskFree)} free · alert at ${s.thresholds.diskUsedPct}%`],
          ['Database', bytes(s.database.bytes), `+ ${bytes(s.database.walBytes)} recent changes`],
          ['Last backup', s.backups.at ? ago(s.now - s.backups.at) : 'None yet', s.backups.at ? `${bytes(s.backups.size ?? 0)} · ${s.backups.count} kept` : 'The nightly backup runs at about 03:40 GMT'],
          ['Server up for', span(s.host.uptimeSec), `${num(s.process.goroutines)} tasks · ${bytes(s.process.heapBytes)} in use`],
        ]} />
      </Section>

      <Section title="Traffic" sub="Every API request (live connections not included). Times in GMT.">
        <nav className="chips" aria-label="Time range">
          <button className={`chip ${range === 'hour' ? 'on' : ''}`} aria-pressed={range === 'hour'} onClick={() => setRange('hour')}>Last hour</button>
          <button className={`chip ${range === 'day' ? 'on' : ''}`} aria-pressed={range === 'day'} onClick={() => setRange('day')}>Last 24 hours</button>
        </nav>
        <TrafficCharts points={points} range={range} totals={totals} p95Line={s.thresholds.p95Ms} />
      </Section>
    </div>
  )
}

function TrafficCharts({ points, range, totals, p95Line }: { points: MetricPoint[]; range: Range; totals: { req: number; e5: number; lim: number }; p95Line: number }) {
  const per = range === 'hour' ? 'minute' : '15 minutes'
  const every = range === 'hour' ? 15 : 24
  const when = (p: MetricPoint) => clock(p.at)
  const slowest = Math.max(0, ...points.map(p => p.p95Ms))
  return (
    <>
      <Bars label={`Requests per ${per}`} labelEvery={every}
        series={[{ name: 'Answered', cls: 'ins--returning' }, { name: 'Refused by the rate limit', cls: 'ins--new' }]}
        defaultReadout={`Requests per ${per} · ${num(totals.req)} in total, ${num(totals.lim)} refused by the rate limit`}
        items={points.map(p => ({
          key: String(p.at), label: when(p), value: p.requests, parts: [p.requests - p.limited, p.limited],
          readout: `${when(p)}: ${num(p.requests)} requests · ${num(p.limited)} rate-limited · ${num(p.errors4xx - p.limited)} other client errors`,
        }))} />
      <Bars label={`Server errors per ${per}`} labelEvery={every} height={70}
        series={[{ name: 'Server errors (5xx)', cls: 'ins--bad' }]}
        defaultReadout={totals.e5 ? `Server errors per ${per} · ${num(totals.e5)} in total` : 'Server errors · none in this period'}
        items={points.map(p => ({ key: String(p.at), label: when(p), value: p.errors5xx, readout: `${when(p)}: ${num(p.errors5xx)} server errors` }))} />
      <Bars label="Response time" labelEvery={every} height={90}
        defaultReadout={`Response time (95% of requests were at most) · slowest ${slowest} ms · alert past ${p95Line} ms`}
        items={points.map(p => ({ key: String(p.at), label: when(p), value: p.p95Ms, readout: `${when(p)}: half within ${p.p50Ms} ms, 95% within ${p.p95Ms} ms` }))} />
      <details className="ins__table">
        <summary className="small">Show as a table</summary>
        <table>
          <thead><tr><th>From (GMT)</th><th>Requests</th><th>Rate-limited</th><th>Server errors</th><th>Half within</th><th>95% within</th></tr></thead>
          <tbody>
            {[...points].reverse().filter(p => p.requests).map(p => (
              <tr key={p.at}><td>{when(p)}</td><td>{num(p.requests)}</td><td>{num(p.limited)}</td><td>{num(p.errors5xx)}</td><td>{p.p50Ms} ms</td><td>{p.p95Ms} ms</td></tr>
            ))}
          </tbody>
        </table>
      </details>
    </>
  )
}
