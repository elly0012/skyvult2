import { Check, Gift, Info, Lock, ShoppingBag } from 'lucide-react'
import { useCallback, useState } from 'react'
import { api, type LedgerEntry, type ShopItem, type User, type Wallet as WalletData } from '../api'
import { Art, artSrcSet } from '../components/Art'
import { Empty } from '../components/Mascot'
import { Burst, CountUp, WaitRing } from '../components/Wait'
import { duration, fmt, navigate, timeAgo, useAsync, useNow } from '../hooks'

const DAY = 86_400_000

/**
 * Points in and out. "Get points" is free (daily claim, invites); "Spend points" unlocks avatars.
 * There is deliberately no way to buy points with money or turn them into money.
 */
export function Wallet({ me, tab = 'get' }: { me: User; tab?: 'get' | 'spend' }) {
  const { data: wallet, error, reload } = useAsync(() => api.getWallet(), [me.points])

  return (
    <div className="screen">
      <section className="glass wallet-hero">
        <div>
          <span className="muted small">Balance</span>
          <div className="wallet-hero__value">
            <Art name="currency-spark" size={34} />
            <CountUp value={me.points} format={fmt} ms={700} />
            <small>PTS</small>
          </div>
          <span className="muted small"><Info size={12} /> Free play points · no cash value</span>
        </div>
        <img src="/sorofam/art/points-treasure.webp" srcSet={artSrcSet('/sorofam/art/points-treasure.webp')} sizes="120px" width={120} height={120} alt="" className="wallet-hero__art" />
      </section>

      <div className="segmented" role="tablist" style={{ ['--n' as string]: 2 }}>
        <span className="segmented__pill" style={{ ['--i' as string]: tab === 'get' ? 0 : 1 }} aria-hidden="true" />
        <button role="tab" aria-selected={tab === 'get'} className={tab === 'get' ? 'on' : ''} onClick={() => navigate('wallet')}>
          <Gift size={15} /> Get points
        </button>
        <button role="tab" aria-selected={tab === 'spend'} className={tab === 'spend' ? 'on' : ''} onClick={() => navigate('wallet/spend')}>
          <ShoppingBag size={15} /> Spend points
        </button>
      </div>

      {error && <p className="error">{error}</p>}

      {tab === 'get' ? (
        <>
          {wallet && <Daily wallet={wallet} onClaimed={reload} />}
          <button className="glass feature-row" onClick={() => navigate('invite')}>
            <Art name="rooms-invite" size={40} />
            <span><b>Invite friends</b><span className="muted small">20 points for each friend who plays 4 rounds</span></span>
            <span className="feature-row__go">→</span>
          </button>
          <button className="glass feature-row" onClick={() => navigate('tournaments')}>
            <Art name="badges-gold" size={40} />
            <span><b>Free tournaments</b><span className="muted small">Win badges — no entry cost</span></span>
            <span className="feature-row__go">→</span>
          </button>
          <section>
            <h3>Activity</h3>
            {wallet && <Ledger entries={wallet.ledger} />}
          </section>
        </>
      ) : (
        <Shop me={me} />
      )}
    </div>
  )
}

/** The daily claim: a ring that fills over the 24h wait, then a pulsing button and a burst on claim. */
function Daily({ wallet, onClaimed }: { wallet: WalletData; onClaimed: () => void }) {
  const now = useNow(1000)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [claimed, setClaimed] = useState(0)
  const ready = now >= wallet.daily.availableAt

  async function claim() {
    if (busy) return
    setBusy(true)
    setError(null)
    try {
      await api.claimDaily()
      setClaimed(c => c + 1)
      onClaimed()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className={`glass daily ${ready ? 'daily--ready' : ''}`}>
      <span className="daily__ring">
        {ready
          ? <span className="daily__gift"><Art name="currency-pouch" size={44} className="float" /></span>
          : <WaitRing endsAt={wallet.daily.availableAt} totalMs={DAY} size={72}><Art name="currency-pouch" size={32} /></WaitRing>}
        {claimed > 0 && <Burst key={claimed} count={12} tone="up" />}
      </span>
      <div className="daily__text">
        <b>Daily points</b>
        {ready
          ? <span className="muted small">+{wallet.daily.amount} points are ready for you</span>
          : <span className="muted small">Next +{wallet.daily.amount} in <span className="num">{duration(wallet.daily.availableAt - now)}</span></span>}
        {error && <span className="error small">{error}</span>}
      </div>
      {ready
        ? <button className="cta" disabled={busy} onClick={claim}>Claim +{wallet.daily.amount}</button>
        : <span className="pill"><Lock size={12} /> Claimed today</span>}
    </section>
  )
}

const ledgerArt = (e: LedgerEntry) =>
  e.kind === 'round' && e.label.startsWith('Stake returned') ? 'currency-returned' : e.amount >= 0 ? 'currency-credit' : 'currency-debit'

export function Ledger({ entries, limit }: { entries: LedgerEntry[]; limit?: number }) {
  if (!entries.length) return <Empty text="No activity yet" art="art-points-treasure" />
  return (
    <ul className="glass ledger">
      {entries.slice(0, limit).map(e => (
        <li key={e.id}>
          <Art name={ledgerArt(e)} size={30} />
          <span className="ledger__label">
            <span>{e.label}</span>
            <span className="muted small">{timeAgo(e.at)}</span>
          </span>
          <span className="ledger__amount">
            <b className={e.amount >= 0 ? 'pos' : ''}>{e.amount >= 0 ? '+' : '−'}{fmt(Math.abs(e.amount))}</b>
            <span className="muted small num">{fmt(e.balance)}</span>
          </span>
        </li>
      ))}
    </ul>
  )
}

function Shop({ me }: { me: User }) {
  const { data: items, error, reload } = useAsync(() => api.listShop(), [me.points, me.avatar])
  const [busy, setBusy] = useState<string | null>(null)
  const [msg, setMsg] = useState<string | null>(null)

  const act = useCallback(async (item: ShopItem) => {
    if (busy) return
    setBusy(item.id)
    setMsg(null)
    try {
      if (!item.owned) await api.buyItem(item.id)
      await api.equipItem(item.id)
      reload()
    } catch (e) {
      setMsg((e as Error).message)
    } finally {
      setBusy(null)
    }
  }, [busy, reload])

  return (
    <section>
      <h3>Avatars</h3>
      <p className="muted small">Spend points on a new look. Points spent here are gone — they can't be refunded or cashed out.</p>
      {error && <p className="error">{error}</p>}
      {msg && <p className="error" role="alert">{msg}</p>}
      <div className="shop">
        {items?.map(item => {
          const short = !item.owned && me.points < item.price
          return (
            <div key={item.id} className={`glass shop__item ${item.equipped ? 'is-on' : ''}`}>
              <Art name={item.asset as never} size={64} />
              <b>{item.name}</b>
              <button className={item.equipped ? 'pill' : 'cta cta--small'} disabled={item.equipped || short || busy === item.id}
                onClick={() => act(item)}>
                {item.equipped ? <><Check size={13} /> Wearing</>
                  : item.owned ? 'Wear'
                  : item.price === 0 ? 'Free'
                  : <><Art name="currency-spark-mini" size={14} /> {item.price}</>}
              </button>
            </div>
          )
        })}
      </div>
    </section>
  )
}
