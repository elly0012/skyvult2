/**
 * Skyvult notification templates: email (subject + plain text + HTML) and SMS (short text).
 *
 * Framework-free on purpose (no DOM, no React): the backend can import this file as-is to render
 * the real messages, and the app uses it for previews. Rules every template follows:
 *  - Points are virtual and have no cash value; never imply winnings, prizes or money.
 *  - Never include a password. Codes and links expire and say so.
 *  - Every non-account message says why it was sent and how to stop it (email footer, SMS "Opt out in Profile").
 *  - SMS stays within one GSM-7 segment (160 chars) where possible; plain ASCII, no emoji.
 */

export type TemplateId =
  | 'welcome' | 'password-reset' | 'phone-code' | 'team-reply' | 'tournament-starting'
  | 'daily-ready' | 'invite-reward' | 'announcement' | 'test'

export type Topic = 'account' | 'team' | 'tournaments' | 'daily' | 'invites' | 'news'

export interface TemplateData {
  name?: string
  /** One-time link (password reset) or code (phone check). */
  link?: string
  code?: string
  minutes?: number
  tournament?: string
  startsAt?: string      // already formatted for the player, e.g. "18:00"
  points?: number
  friend?: string
  subject?: string       // announcement
  text?: string          // announcement / team reply body
  appUrl?: string
  prefsUrl?: string
  unsubscribeUrl?: string
}

export interface RenderedEmail { subject: string; text: string; html: string; topic: Topic }
export interface RenderedSms { text: string; topic: Topic; segments: number }

export const TEMPLATES: { id: TemplateId; label: string; topic: Topic; sms: boolean }[] = [
  { id: 'welcome', label: 'Welcome', topic: 'account', sms: false },
  { id: 'password-reset', label: 'Password reset', topic: 'account', sms: false },
  { id: 'phone-code', label: 'Phone check code', topic: 'account', sms: true },
  { id: 'team-reply', label: 'Reply from the team', topic: 'team', sms: true },
  { id: 'tournament-starting', label: 'Tournament starting', topic: 'tournaments', sms: true },
  { id: 'daily-ready', label: 'Daily points ready', topic: 'daily', sms: true },
  { id: 'invite-reward', label: 'Invite reward', topic: 'invites', sms: true },
  { id: 'announcement', label: 'Announcement', topic: 'news', sms: true },
  { id: 'test', label: 'Test message', topic: 'account', sms: true },
]

export const SAMPLE: TemplateData = {
  name: 'Kofi', link: 'https://skyvult.com/reset#token', code: '482915', minutes: 30,
  tournament: 'Hourly Sprint', startsAt: '18:00', points: 20, friend: 'Ama',
  subject: 'New room: Calm Waters', text: 'A slower chart for warming up is live now. See you in the rooms!',
  appUrl: 'https://skyvult.com', prefsUrl: 'https://skyvult.com/#/profile', unsubscribeUrl: 'https://skyvult.com/u/abc',
}

const BRAND = 'Skyvult'
const NO_CASH = 'Skyvult uses fictional charts and virtual points only. Points have no cash value.'

/** Message content per template: a subject, short paragraphs, an optional button, and the SMS line. */
function content(id: TemplateId, d: TemplateData): { subject: string; lines: string[]; cta?: { label: string; url: string }; sms: string } {
  const hi = d.name ? `Hi ${d.name},` : 'Hi,'
  const app = d.appUrl ?? 'https://skyvult.com'
  switch (id) {
    case 'welcome':
      return { subject: `Welcome to ${BRAND}`, lines: [hi, 'Your account is ready, with 100 points to start. Read the line, call the next move: up or down.', 'New free points are waiting for you every day.'], cta: { label: 'Make your first call', url: app }, sms: `Welcome to ${BRAND}! Your account is ready. ${app}` }
    case 'password-reset':
      return { subject: `Reset your ${BRAND} password`, lines: [hi, `Someone asked to reset the password for this account. The link works once and expires in ${d.minutes ?? 30} minutes.`, "If it wasn't you, ignore this email: your password stays the same."], cta: { label: 'Choose a new password', url: d.link ?? app }, sms: `${BRAND}: use the link in your email to reset your password. Not you? Ignore it.` }
    case 'phone-code':
      return { subject: `Your ${BRAND} code`, lines: [hi, `Your code is ${d.code}. It expires in ${d.minutes ?? 10} minutes.`], sms: `${d.code} is your ${BRAND} code. It expires in ${d.minutes ?? 10} min. Never share it, we will never ask for it.` }
    case 'team-reply':
      return { subject: `The ${BRAND} team replied`, lines: [hi, 'You have a new reply from the Skyvult team:', `"${clip(d.text ?? '', 280)}"`], cta: { label: 'Open the chat', url: `${app}/#/chat/team` }, sms: `${BRAND}: the team replied to your message. Open the app to read it. Opt out in Profile` }
    case 'tournament-starting':
      return { subject: `${d.tournament ?? 'Your tournament'} starts at ${d.startsAt ?? 'soon'}`, lines: [hi, `${d.tournament ?? 'Your tournament'} starts at ${d.startsAt ?? 'soon'}. It's free to play; winners earn badges for their profile.`], cta: { label: 'Go to tournaments', url: `${app}/#/tournaments` }, sms: `${BRAND}: ${d.tournament ?? 'your tournament'} starts at ${d.startsAt ?? 'soon'}. Free to play. Opt out in Profile` }
    case 'daily-ready':
      return { subject: `Your free daily points are ready`, lines: [hi, `+${d.points ?? 20} free points are waiting in your wallet.`], cta: { label: 'Claim them', url: `${app}/#/wallet` }, sms: `${BRAND}: +${d.points ?? 20} free daily points are ready in your wallet. Opt out in Profile` }
    case 'invite-reward':
      return { subject: `${d.friend ?? 'Your friend'} played 4 rounds: +${d.points ?? 20} points`, lines: [hi, `${d.friend ?? 'Your friend'} joined with your code and played 4 rounds, so +${d.points ?? 20} points are in your wallet.`], cta: { label: 'Invite more friends', url: `${app}/#/invite` }, sms: `${BRAND}: ${d.friend ?? 'your friend'} played 4 rounds. +${d.points ?? 20} points added. Opt out in Profile` }
    case 'announcement':
      return { subject: d.subject ?? `News from ${BRAND}`, lines: [hi, d.text ?? ''], cta: { label: `Open ${BRAND}`, url: app }, sms: `${BRAND}: ${d.text ?? ''} Opt out in Profile` }
    case 'test':
      return { subject: `${BRAND} test message`, lines: [hi, 'This is a test. If you can read it, notifications reach you here.'], sms: `${BRAND} test: notifications reach this phone.` }
  }
}

const TOPIC_WHY: Record<Topic, string> = {
  account: 'You get this because it is about your Skyvult account. It can’t be turned off.',
  team: 'You get this because you turned on replies from the team.',
  tournaments: 'You get this because you turned on tournament reminders.',
  daily: 'You get this because you turned on daily points reminders.',
  invites: 'You get this because you turned on invite updates.',
  news: 'You get this because you opted in to Skyvult news.',
}

export function renderEmail(id: TemplateId, d: TemplateData = {}): RenderedEmail {
  const topic = TEMPLATES.find(t => t.id === id)!.topic
  const c = content(id, d)
  const prefs = d.prefsUrl ?? `${d.appUrl ?? 'https://skyvult.com'}/#/profile`
  const footer = [TOPIC_WHY[topic], topic === 'account' ? `Settings: ${prefs}` : `Change what you get: ${prefs} · Unsubscribe: ${d.unsubscribeUrl ?? prefs}`, NO_CASH]
  const text = [...c.lines, c.cta ? `${c.cta.label}: ${c.cta.url}` : '', '', '—', ...footer].filter((l, i, a) => l !== '' || a[i - 1] !== '').join('\n\n')
  const p = (s: string) => `<p style="margin:0 0 14px;font:16px/1.5 Inter,Segoe UI,Arial,sans-serif;color:#F8FAFC">${esc(s)}</p>`
  const html = `<!doctype html><html><body style="margin:0;background:#10132A">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#10132A"><tr><td align="center" style="padding:28px 14px">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:520px;background:#171B38;border:1px solid #2A2F55;border-radius:18px">
<tr><td style="padding:26px 26px 6px;font:800 22px/1 Inter,Segoe UI,Arial,sans-serif;color:#F8FAFC;letter-spacing:-.5px">Sky<span style="color:#C1F162">vult</span></td></tr>
<tr><td style="padding:16px 26px 8px">${c.lines.map(p).join('')}
${c.cta ? `<a href="${esc(c.cta.url)}" style="display:inline-block;margin:6px 0 10px;padding:14px 22px;border-radius:12px;background:#C1F162;color:#10132A;font:800 16px/1 Inter,Segoe UI,Arial,sans-serif;text-decoration:none">${esc(c.cta.label)}</a>` : ''}
</td></tr>
<tr><td style="padding:14px 26px 24px;border-top:1px solid #2A2F55">${footer.map(f => `<p style="margin:0 0 6px;font:12.5px/1.5 Inter,Segoe UI,Arial,sans-serif;color:#A6ABC6">${linkify(f)}</p>`).join('')}</td></tr>
</table></td></tr></table></body></html>`
  return { subject: c.subject, text, html, topic }
}

export function renderSms(id: TemplateId, d: TemplateData = {}): RenderedSms {
  const topic = TEMPLATES.find(t => t.id === id)!.topic
  const text = ascii(content(id, d).sms).replace(/\s+/g, ' ').trim()
  return { text, topic, segments: smsSegments(text) }
}

/** GSM-7 segments: 160 chars for one, 153 each when split. (Text is ASCII-folded first.) */
export function smsSegments(text: string) {
  return text.length <= 160 ? 1 : Math.ceil(text.length / 153)
}

const clip = (s: string, n: number) => (s.length > n ? s.slice(0, n - 1) + '…' : s)
const esc = (s: string) => s.replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]!)
const linkify = (s: string) => esc(s).replace(/(https?:\/\/[^\s·]+)/g, '<a href="$1" style="color:#C1F162">$1</a>')
/** SMS: fold typographic characters so the message stays in the cheap GSM-7 alphabet. */
const ascii = (s: string) => s.replace(/[‘’]/g, "'").replace(/[“”]/g, '"').replace(/[–—]/g, '-').replace(/…/g, '...').replace(/[^\x20-\x7E]/g, '')
