// Real backend client. Endpoints are described in ../../API.md.
import type { RoundLogEntry, Missions, League, SystemHealth,
  AdminInsights, AdminOverview, AdminPlayer, AdminRoom, CommunityEvent, CommunityMessage, RoomReaction, ChatMessage, ChatThread, GameApi, HistoryEntry, InvestorLead, LeaderboardEntry,
  PlayerActivity, Referral, Room, RoundState, ShopItem, Tournament, User, Wallet,
} from './types'

export function createHttpApi(baseUrl: string): GameApi {
  const base = baseUrl === 'same-origin' ? '' : baseUrl.replace(/\/$/, '')
  const wsBase = (base || location.origin).replace(/^http/, 'ws')

  async function req<T>(path: string, init?: RequestInit): Promise<T> {
    const res = await fetch(`${base}/api${path}`, {
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      ...init,
    })
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as { error?: string } | null
      throw new Error(body?.error ?? `Request failed (${res.status})`, { cause: res.status })
    }
    return res.status === 204 ? (undefined as T) : (res.json() as Promise<T>)
  }

  const post = <T,>(path: string, body?: unknown) =>
    req<T>(path, { method: 'POST', body: body === undefined ? undefined : JSON.stringify(body) })

  // Reconnecting socket that hands every parsed message to onMessage.
  function live<T>(path: string, onMessage: (m: T) => void): () => void {
    let ws: WebSocket | null = null
    let closed = false
    let retry = 500
    const connect = () => {
      ws = new WebSocket(`${wsBase}/ws${path}`)
      ws.onopen = () => { retry = 500 }
      ws.onmessage = (e: MessageEvent<string>) => {
        let m: T
        try { m = JSON.parse(e.data) as T } catch { return } // never let one bad frame break the feed
        onMessage(m)
      }
      ws.onclose = () => {
        if (closed) return
        setTimeout(connect, retry)
        retry = Math.min(retry * 2, 8000)
      }
    }
    connect()
    return () => { closed = true; ws?.close() }
  }

  const patch = <T,>(path: string, body: unknown) => req<T>(path, { method: 'PATCH', body: JSON.stringify(body) })

  return {
    // 401 from /auth/session means signed out.
    getSession: () => req<User>('/auth/session').catch(e => ((e as Error).cause === 401 ? null : Promise.reject(e as Error))),
    signUp: input => post<User>('/auth/signup', input),
    signIn: input => post<User>('/auth/signin', input),
    signOut: () => post<void>('/auth/signout'),
    requestPasswordReset: email => post<void>('/auth/password-reset', { email }),
    confirmPasswordReset: (token, password) => post<void>('/auth/password-reset/confirm', { token, password }),
    signInWithGoogle: (credential, referralCode) => post<User>('/auth/google', { credential, referralCode }),
    updateProfile: body => patch<User>('/me', body),

    getMe: () => req<User>('/me'),
    listRooms: () => req<Room[]>('/rooms'),
    getHistory: () => req<HistoryEntry[]>('/history'),
    getMissions: () => req<Missions>('/missions'),
    getLeague: () => req<League>('/league'),
    getRoundLog: (roomId, limit = 10) => req<RoundLogEntry[]>(`/rooms/${encodeURIComponent(roomId)}/rounds?limit=${limit}`),
    predict: (roomId, roundId, pick) => post<void>(`/rooms/${roomId}/rounds/${roundId}/prediction`, { pick }),
    subscribeRoom: (roomId, onState) => live<RoundState>(`/rooms/${roomId}`, onState),
    sendReaction: (roomId, stickerId) => post<RoomReaction>(`/rooms/${roomId}/reactions`, { stickerId }),
    subscribeReactions: (roomId, onReaction) => live<RoomReaction>(`/rooms/${roomId}/reactions`, onReaction),
    subscribeMe: onUser => live<User>('/me', onUser),

    getCommunity: () => req<CommunityMessage[]>('/community'),
    postCommunity: text => post<CommunityMessage>('/community', { text }),
    reportCommunity: id => post<void>(`/community/${id}/report`),
    subscribeCommunity: onEvent => live<CommunityEvent>('/community', onEvent),

    getLeaderboard: period => req<LeaderboardEntry[]>(`/leaderboard?period=${period}`),

    listTournaments: () => req<Tournament[]>('/tournaments'),
    joinTournament: id => post<void>(`/tournaments/${id}/join`),
    getStandings: id => req<LeaderboardEntry[]>(`/tournaments/${id}/standings`),

    getMyThread: () => req<ChatMessage[]>('/chat'),
    sendMessage: text => post<ChatMessage>('/chat', { text }),
    subscribeChat: onMessage => live<ChatMessage>('/chat', onMessage),

    getWallet: () => req<Wallet>('/wallet'),
    claimDaily: () => post<Wallet>('/wallet/daily'),
    listShop: () => req<ShopItem[]>('/shop'),
    buyItem: id => post<void>(`/shop/${id}/buy`),
    equipItem: id => post<void>(`/shop/${id}/equip`),

    getReferral: () => req<Referral>('/referral'),

    submitInvestorInterest: input => post<void>('/investors/interest', input),

    listThreads: () => req<ChatThread[]>('/admin/chat'),
    getThread: id => req<ChatMessage[]>(`/admin/chat/${id}`),
    reply: (id, text) => post<ChatMessage>(`/admin/chat/${id}`, { text }),
    getAdminOverview: () => req<AdminOverview>('/admin/overview'),
    listPlayers: q => req<AdminPlayer[]>(`/admin/players?q=${encodeURIComponent(q)}`),
    getPlayerActivity: id => req<PlayerActivity>(`/admin/players/${encodeURIComponent(id)}/activity`),
    getInsights: () => req<AdminInsights>('/admin/insights'),
    getSystem: () => req<SystemHealth>('/admin/system'),
    adjustPoints: (id, amount, reason) => post<void>(`/admin/players/${id}/points`, { amount, reason }),
    setPlayerStatus: (id, status) => post<void>(`/admin/players/${id}/status`, { status }),
    listAdminRooms: () => req<AdminRoom[]>('/admin/rooms'),
    setRoomPaused: (id, paused) => post<void>(`/admin/rooms/${id}/paused`, { paused }),
    createTournament: input => post<void>('/admin/tournaments', input),
    listInvestorLeads: () => req<InvestorLead[]>('/admin/investor-leads'),
    removeCommunity: id => req<void>(`/admin/community/${id}`, { method: 'DELETE' }),

    getNotificationPrefs: () => req('/me/notifications'),
    updateNotificationPrefs: topics => req('/me/notifications', { method: 'PATCH', body: JSON.stringify({ topics }) }),
    startPhoneCheck: phone => req('/me/phone', { method: 'POST', body: JSON.stringify({ phone }) }),
    confirmPhone: code => req('/me/phone/confirm', { method: 'POST', body: JSON.stringify({ code }) }),
    removePhone: () => req('/me/phone', { method: 'DELETE' }),
    sendTestNotification: (template, channel) => req('/admin/notifications/test', { method: 'POST', body: JSON.stringify({ template, channel }) }),
    sendAnnouncement: input => req('/admin/notifications/announce', { method: 'POST', body: JSON.stringify(input) }),
    listOutbox: (limit = 30) => req(`/admin/notifications/outbox?limit=${limit}`),
  }
}
