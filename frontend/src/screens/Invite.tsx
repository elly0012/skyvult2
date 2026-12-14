import { Check, Copy, Share2 } from 'lucide-react'
import { useState } from 'react'
import { api } from '../api'
import { Art, Avatar } from '../components/Art'
import { Empty } from '../components/Mascot'
import { fmt, timeAgo, useAsync } from '../hooks'
import { sound } from '../sound/manager'

export function Invite() {
  const { data: ref, error } = useAsync(() => api.getReferral(), [])
  const [copied, setCopied] = useState<'code' | 'link' | null>(null)

  async function copy(what: 'code' | 'link') {
    if (!ref) return
    try {
      await navigator.clipboard.writeText(what === 'code' ? ref.code : ref.link)
      sound.play('invite')
      setCopied(what)
      setTimeout(() => setCopied(null), 1600)
    } catch { /* clipboard blocked: the text is visible to copy by hand */ }
  }

  async function share() {
    if (!ref) return
    const data = { title: 'Skyvult', text: `Call the chart with me on Skyvult. Use my code ${ref.code} for +${ref.friendBonus} points.`, url: ref.link }
    if (navigator.share) { try { await navigator.share(data) } catch { /* cancelled */ } }
    else void copy('link')
  }

  if (error) return <div className="screen"><p className="error">{error}</p></div>
  if (!ref) return <div className="screen screen--center muted">Loading…</div>

  return (
    <div className="screen">
      <section className="glass invite-hero">
        <Art name="rooms-invite" size={72} className="float" />
        <h2>Invite friends, earn points</h2>
        <p className="muted">Your friend gets <b>+{ref.friendBonus}</b> when they join with your code. You get <b>+{ref.rewardPerFriend}</b> once they've played 4 rounds.</p>

        <div className="invite-code">
          <span className="invite-code__value num">{ref.code}</span>
          <button className="icon-btn" data-sound="none" onClick={() => copy('code')} aria-label="Copy code">
            {copied === 'code' ? <Check size={18} /> : <Copy size={18} />}
          </button>
        </div>
        <div className="invite-actions">
          <button className="cta" data-sound="none" onClick={() => { sound.play('invite'); void share() }}><Share2 size={16} /> Share invite</button>
          <button className="btn-ghost" data-sound="none" onClick={() => copy('link')}>{copied === 'link' ? <><Check size={15} /> Copied</> : <><Copy size={15} /> Copy link</>}</button>
        </div>
      </section>

      <div className="grid grid--2">
        <div className="glass stat"><div className="stat__value">{ref.friends.length}</div><div className="muted small">Friends joined</div></div>
        <div className="glass stat"><div className="stat__value">+{fmt(ref.pointsEarned)}</div><div className="muted small">Points earned</div></div>
      </div>

      <section>
        <h3>Your friends</h3>
        {ref.friends.length === 0 ? <Empty text="No friends yet — share your code!" /> : (
          <ul className="glass rows">
            {ref.friends.map(f => (
              <li key={f.name + f.joinedAt} className="row">
                <Avatar id={f.name.toLowerCase()} size={32} />
                <span className="row__main"><b>{f.name}</b><span className="muted small">Joined {timeAgo(f.joinedAt)}</span></span>
                {f.status === 'qualified'
                  ? <span className="pill pill--up">+{ref.rewardPerFriend} earned</span>
                  : <span className="pill">Playing…</span>}
              </li>
            ))}
          </ul>
        )}
      </section>

      <p className="muted small note">
        Rewards are play points only. Inviting yourself or using several accounts can get all of them suspended.
      </p>
    </div>
  )
}
