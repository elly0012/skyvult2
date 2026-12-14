import { WifiOff } from 'lucide-react'
import { useEffect, useState } from 'react'

/** A small strip while the device is offline. Picks need the server, so say so instead of freezing silently. */
export function OfflineNotice() {
  const [offline, setOffline] = useState(() => typeof navigator !== 'undefined' && navigator.onLine === false)
  useEffect(() => {
    const on = () => setOffline(false), off = () => setOffline(true)
    addEventListener('online', on); addEventListener('offline', off)
    return () => { removeEventListener('online', on); removeEventListener('offline', off) }
  }, [])
  if (!offline) return null
  return (
    <div className="offline" role="status">
      <WifiOff size={15} /> Offline · reconnecting when you're back
    </div>
  )
}
