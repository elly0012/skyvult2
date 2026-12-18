import {
  BookOpen, ChevronRight, Ellipsis, LogOut, Medal, ShieldAlert, TrendingUp, Trophy, Wallet as WalletIcon, type LucideIcon,
} from 'lucide-react'
import { OfflineNotice } from './components/OfflineNotice'
import { lazy, Suspense, useEffect, useState } from 'react'
import { api, usingMock, type Room, type Tournament, type User } from './api'
import type { SoroFamAsset } from './assets'
import { Art, Avatar } from './components/Art'
import { PlayerChat } from './components/ChatPanel'
import { SkyvultLogo } from './components/Mascot'
import { Sheet } from './components/Sheet'
import { sound } from './sound/manager'
import { MusicToggle } from './sound/MusicToggle'
import { AchievementToast, LevelUpToast } from './stickers/Achievement'
import { LevelPip, LevelRow } from './components/Level'
import { Balance as AnimatedBalance } from './stickers/Badges'
import { navigate, useAsync, useHashRoute, useMediaQuery, useSession } from './hooks'
import { Auth } from './screens/Auth'
import { Leaderboard } from './screens/Leaderboard'
import { Play } from './screens/Play'
import { Rooms } from './screens/Rooms'

// Screens other than Play load on demand, then all of them are fetched while the app is idle,
// so the first visit is small and later navigation is still instant.
const screens = {
  Admin: () => import('./screens/Admin'),
  Chat: () => import('./screens/Chat'),
  History: () => import('./screens/History'),
  Investors: () => import('./screens/Investors'),
  Invite: () => import('./screens/Invite'),
  Privacy: () => import('./screens/Privacy'),
  Profile: () => import('./screens/Profile'),
  SoundLab: () => import('./screens/SoundLab'),
  StickerLab: () => import('./screens/StickerLab'),
  Tournaments: () => import('./screens/Tournaments'),
  Wallet: () => import('./screens/Wallet'),
}
const Admin = lazy(() => screens.Admin().then(m => ({ default: m.Admin })))
const Chat = lazy(() => screens.Chat().then(m => ({ default: m.Chat })))
const History = lazy(() => screens.History().then(m => ({ default: m.History })))
const Investors = lazy(() => screens.Investors().then(m => ({ default: m.Investors })))
const Privacy = lazy(() => screens.Privacy().then(m => ({ default: m.Privacy })))
const Invite = lazy(() => screens.Invite().then(m => ({ default: m.Invite })))
const Profile = lazy(() => screens.Profile().then(m => ({ default: m.Profile })))
const SoundLab = lazy(() => screens.SoundLab().then(m => ({ default: m.SoundLab })))
const StickerLab = lazy(() => screens.StickerLab().then(m => ({ default: m.StickerLab })))
const Tournaments = lazy(() => screens.Tournaments().then(m => ({ default: m.Tournaments })))
const Wallet = lazy(() => screens.Wallet().then(m => ({ default: m.Wallet })))

function prefetchScreens() {
  const c = (navigator as Navigator & { connection?: { saveData?: boolean; effectiveType?: string } }).connection
  if (c?.saveData || /2g/.test(c?.effectiveType ?? '')) return
  const run = () => Object.values(screens).forEach(load => { load().catch(() => {}) })
  if ('requestIdleCallback' in window) requestIdleCallback(run, { timeout: 5000 })
  else setTimeout(run, 2500)
}

type Page = 'play' | 'rooms' | 'tournaments' | 'leaderboard' | 'wallet' | 'invite' | 'chat' | 'history' | 'profile' | 'admin' | 'lab' | 'sounds'

// Skyvult UI art where the set has an icon; Lucide (styled to match its ivory stroke) otherwise.
type NavIcon = SoroFamAsset | LucideIcon
interface NavItem { id: Page; label: string; short: string; icon: NavIcon; admin?: boolean }
const NAV: NavItem[] = [
  { id: 'play', label: 'Play', short: 'Play', icon: 'ui-play' },
  { id: 'tournaments', label: 'Tournaments', short: 'Cups', icon: Trophy },
  { id: 'leaderboard', label: 'Leaderboard', short: 'Ranks', icon: Medal },
  { id: 'wallet', label: 'Wallet', short: 'Wallet', icon: WalletIcon },
  { id: 'rooms', label: 'Rooms', short: 'Rooms', icon: 'ui-rooms' },
  { id: 'invite', label: 'Invite friends', short: 'Invite', icon: 'ui-invite' },
  { id: 'chat', label: 'Chat', short: 'Chat', icon: 'ui-feedback' },
  { id: 'history', label: 'History', short: 'History', icon: 'ui-history' },
  { id: 'profile', label: 'Profile', short: 'Me', icon: 'ui-profile' },
  { id: 'admin', label: 'Admin', short: 'Admin', icon: ShieldAlert, admin: true },
]
// Chat is one tap away on phones; Tournaments moves to More (the Hourly Sprint card on Play also links to it).
const TABBAR: Page[] = ['play', 'chat', 'leaderboard', 'wallet']
const PAGES = new Set<string>([...NAV.map(n => n.id), 'lab', 'sounds'])

function NavGlyph({ icon, size = 22 }: { icon: NavIcon; size?: number }) {
  if (typeof icon === 'string') return <Art name={icon} size={size} className="nav-glyph" />
  const Icon = icon
  return <Icon size={size} className="nav-glyph" />
}

export function App() {
  const [me, setMe] = useSession()
  const { parts, query } = useHashRoute()

  // Public pages first: they work signed in or out.
  if (parts[0] === 'privacy') return <Suspense fallback={<div className="boot"><SkyvultLogo height={36} /></div>}><Privacy signedIn={!!me} /></Suspense>
  if (parts[0] === 'investors') return <Suspense fallback={<div className="boot"><SkyvultLogo height={36} /></div>}><Investors signedIn={!!me} /></Suspense>
  if (me === undefined) return <div className="boot"><SkyvultLogo height={36} /></div>
  // The link from the reset email works signed in or out; saving the new password ends every session.
  if (parts[0] === 'reset') {
    return <Auth key="reset" initial="newpass" resetToken={query.token} onSignedIn={u => { setMe(u); navigate('play') }} />
  }
  if (!me) {
    return <Auth key={parts[0] ?? ''} initial={parts[0] === 'signup' ? 'signup' : 'signin'} referral={parts[0] === 'join' ? query.ref : undefined}
      onSignedIn={u => { setMe(u); navigate('play') }} />
  }
  return <Shell me={me} parts={parts} onSignOut={async () => { await api.signOut(); setMe(null); navigate('') }} />
}

function Shell({ me, parts, onSignOut }: { me: User; parts: string[]; onSignOut: () => void }) {
  const page: Page = PAGES.has(parts[0]) ? (parts[0] as Page) : 'play'
  const wide = useMediaQuery('(min-width: 1240px)')
  const [rooms, setRooms] = useState<Room[]>([])
  const [roomId, setRoomId] = useState<string | null>(null)
  const [tournament, setTournament] = useState<Tournament | undefined>()
  const [error, setError] = useState<string | null>(null)
  const [more, setMore] = useState(false)
  const [unread, setUnread] = useState(0)
  const isAdmin = me.role === 'admin'

  // Reload on page change so a room an admin paused (or resumed) disappears (or returns) for players.
  useEffect(prefetchScreens, [])
  // Background music belongs to the game: it plays on Play (and the dev sound lab, to test it) and
  // fades out on every other page. Signing out unmounts this, which stops it too.
  useEffect(() => { sound.setInGame(page === 'play' || page === 'sounds') }, [page])
  useEffect(() => () => sound.setInGame(false), [])
  useEffect(() => {
    api.listRooms().then(rs => { setRooms(rs); setRoomId(id => (rs.some(r => r.id === id) ? id : rs[0]?.id ?? null)) }, (e: Error) => setError(e.message))
  }, [isAdmin, page])

  // Unread team replies while the player is elsewhere.
  useEffect(() => {
    if (isAdmin) return
    return api.subscribeChat(m => {
      if (m.author === 'team' && location.hash !== '#/chat/team') { setUnread(n => n + 1); sound.play('notice') }
    })
  }, [isAdmin])
  useEffect(() => { if (page === 'chat' && parts[1] === 'team') setUnread(0) }, [page, parts[1]]) // eslint-disable-line react-hooks/exhaustive-deps

  // Signed-in visitors following an old invite link land on Play.
  useEffect(() => { if (parts[0] === 'join' || parts[0] === 'signup') navigate('play') }, [parts])

  const room = rooms.find(r => r.id === roomId) ?? rooms[0]
  const playRoom = (r: Room, t?: Tournament) => { setRoomId(r.id); setTournament(t); navigate('play') }
  const showRail = wide && page === 'play'
  const nav = NAV.filter(n => !n.admin || isAdmin)
  const inMore = !TABBAR.includes(page)
  const label = (n: NavItem) => n.label
  const hrefFor = (id: string) => (id === 'chat' && unread > 0 ? '#/chat/team' : `#/${id}`)
  const icon = (n: NavItem) => n.icon

  return (
    <div className={`app ${showRail ? 'app--rail' : ''}`}>
      <aside className="sidebar glass">
        <a className="brand" href="#/play" aria-label="Skyvult, back to play"><SkyvultLogo height={36} /></a>
        <nav className="sidebar__nav">
          {nav.map(n => (
            <a key={n.id} href={hrefFor(n.id)} className={`side-link ${page === n.id ? 'on' : ''}`} aria-current={page === n.id ? 'page' : undefined}>
              <NavGlyph icon={icon(n)} /> {label(n)}
              {n.id === 'chat' && unread > 0 && <span className="badge">{unread}</span>}
            </a>
          ))}
        </nav>
        <MusicToggle withLabel />
        <a className="side-link side-link--quiet" href="#/investors"><BookOpen size={18} className="nav-glyph" /> For investors</a>
        <LevelRow xp={me.xp} />
        <a href="#/wallet" className="balance-link"><Balance points={me.points} /></a>
      </aside>

      <header className="topbar glass">
        <a className="brand" href="#/play" aria-label="Skyvult, back to play"><SkyvultLogo height={30} /></a>
        <span className="topbar__right">
          <MusicToggle />
          <a href="#/wallet" className="balance-link" aria-label="Wallet"><Balance points={me.points} /></a>
          <a className="avatar-btn" href="#/profile" aria-label="Profile">
            <Avatar id={me.id} asset={me.avatar} size={34} />
            <LevelPip level={me.xp.level} />
          </a>
        </span>
      </header>

      <OfflineNotice />
      <main className="main" key={page}>
        <Suspense fallback={<div className="screen screen--center muted small">Loading…</div>}>
        {error && <p className="error screen">{error}</p>}
        {page === 'play' && (
          <>
            <Highlights me={me} />
            {room && <Play key={room.id} room={room} tournament={tournament} points={me.points} xp={me.xp}
              onRooms={() => navigate('rooms')} onWallet={() => navigate('wallet')} />}
          </>
        )}
        {page === 'rooms' && <Rooms rooms={rooms} currentId={room?.id ?? ''} onPick={r => playRoom(r)} />}
        {page === 'tournaments' && (
          <Tournaments onPlay={t => { const r = rooms.find(r => r.id === t.roomId); if (r) playRoom(r, t) }} />
        )}
        {page === 'leaderboard' && <Leaderboard />}
        {page === 'wallet' && <Wallet me={me} tab={parts[1] === 'spend' ? 'spend' : 'get'} />}
        {page === 'invite' && <Invite />}
        {page === 'chat' && <Chat me={me} tab={parts[1]} />}
        {page === 'history' && <History />}
        {page === 'profile' && <Profile me={me} onHistory={() => navigate('history')} onSignOut={onSignOut} />}
        {page === 'admin' && <Admin me={me} section={parts[1]} />}
        {page === 'lab' && (usingMock || isAdmin) && <StickerLab />}
        {page === 'sounds' && import.meta.env.DEV && <SoundLab />}
        </Suspense>
      </main>

      {showRail && (
        <aside className="rail">
          <div className="glass"><Leaderboard compact refreshKey={me.points} /></div>
          <div className="glass panel rail__chat">
            <h3><Art name="ui-feedback" size={18} /> Talk to the team</h3>
            {isAdmin
              ? <a className="link" href="#/admin/inbox">Open the inbox <ChevronRight size={14} /></a>
              : <PlayerChat />}
          </div>
        </aside>
      )}

      <nav className="tabbar glass" aria-label="Main">
        <span className="tabbar__pill" style={{ ['--i' as string]: inMore ? 4 : TABBAR.indexOf(page) }} aria-hidden="true" />
        {TABBAR.map(id => NAV.find(n => n.id === id)!).map(n => (
          <a key={n.id} href={hrefFor(n.id)} className={`tab ${page === n.id ? 'tab--active' : ''}`} aria-current={page === n.id ? 'page' : undefined}>
            <NavGlyph icon={n.icon} /> {n.short}
            {n.id === 'chat' && unread > 0 && <span className="badge badge--tab" aria-label={`${unread} unread`}>{unread}</span>}
          </a>
        ))}
        <button className={`tab ${inMore ? 'tab--active' : ''}`} onClick={() => setMore(true)} aria-haspopup="dialog">
          <Ellipsis size={22} className="nav-glyph" /> More
        </button>
      </nav>

      <AchievementToast badges={me.badges} />
      <LevelUpToast level={me.xp.level} />

      <Sheet open={more} onClose={() => setMore(false)} title="More">
        <nav className="more">
          {nav.filter(n => !TABBAR.includes(n.id)).map(n => (
            <a key={n.id} href={hrefFor(n.id)} className={`more__item ${page === n.id ? 'on' : ''}`} onClick={() => setMore(false)}>
              <NavGlyph icon={icon(n)} size={26} />
              <span>{label(n)}</span>
              {n.id === 'chat' && unread > 0 && <span className="badge">{unread}</span>}
            </a>
          ))}
          <a href="#/investors" className="more__item" onClick={() => setMore(false)}><BookOpen size={26} className="nav-glyph" /><span>Investors</span></a>
        </nav>
        <button className="btn-ghost" onClick={() => { setMore(false); onSignOut() }}><LogOut size={15} /> Sign out</button>
      </Sheet>
    </div>
  )
}

/**
 * The few things worth a player's attention right now, as tappable cards above the chart:
 * free points waiting, a live tournament, and inviting friends. Only what's actionable is shown.
 */
function Highlights({ me }: { me: User }) {
  const { data: wallet } = useAsync(() => api.getWallet(), [me.points])
  const { data: cups } = useAsync(() => api.listTournaments(), [])
  // Render once both answers are in, so cards never shift under the player's thumb.
  if (!wallet || !cups) return <div className="highlights highlights--loading" aria-hidden="true" />
  const live = cups.find(t => t.status === 'live')
  const dailyReady = Date.now() >= wallet.daily.availableAt

  const items: { key: string; href: string; art: SoroFamAsset; title: string; text: string; hot?: boolean }[] = []
  if (dailyReady) items.push({ key: 'daily', href: '#/wallet', art: 'currency-pouch', title: `+${wallet.daily.amount} free points`, text: 'Your daily points are ready', hot: true })
  if (live) items.push({ key: 'cup', href: '#/tournaments', art: 'badges-gold', title: live.name, text: live.joined ? 'You\'re in · live now' : 'Live now · free to join' })
  items.push({ key: 'invite', href: '#/invite', art: 'rooms-invite', title: 'Invite friends', text: '+20 points per friend' })

  return (
    <div className="highlights" role="list" aria-label="Highlights">
      {items.map(i => (
        <a key={i.key} role="listitem" href={i.href} className={`glass highlight ${i.hot ? 'highlight--hot' : ''}`}>
          <Art name={i.art} size={34} className={i.hot ? 'float' : undefined} />
          <span><b>{i.title}</b><span className="muted small">{i.text}</span></span>
          {i.hot ? <span className="highlight__dot" aria-hidden="true" /> : <TrendingUp size={14} className="highlight__go" aria-hidden="true" />}
        </a>
      ))}
    </div>
  )
}

function Balance({ points }: { points: number }) {
  return <AnimatedBalance points={points} demo={usingMock} />
}
