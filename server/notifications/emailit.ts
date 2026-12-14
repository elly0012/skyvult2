/**
 * Emailit (https://emailit.com/docs/api-reference/) — transactional email for Skyvult.
 *
 * POST https://api.emailit.com/v2/emails, `Authorization: Bearer secret_…`, JSON body.
 * 200 = accepted and queued (not yet delivered). Limits: 2 emails/second and a daily cap per workspace;
 * 429 carries `retry-after`. Retry 409/429/5xx with the same Idempotency-Key (replayed for 24 h).
 * Server only: the key must never reach the browser.
 */
import { createHmac, timingSafeEqual } from 'node:crypto'

export interface EmailitConfig {
  apiKey: string                 // EMAILIT_API_KEY ("secret_…", scope "sending" is enough)
  from: string                   // EMAIL_FROM, e.g. "Skyvult <hello@mail.skyvult.app>" on a verified domain
  replyTo?: string               // EMAIL_REPLY_TO
  baseUrl?: string               // default https://api.emailit.com/v2
  fetch?: typeof fetch           // for tests
}

export interface OutgoingEmail {
  to: string
  subject: string
  html: string
  text: string
  /** Stable per (template, user, event): a retry never sends twice. Letters, digits, - and _, max 256. */
  idempotencyKey: string
  /** One-click unsubscribe URL for non-account email (adds List-Unsubscribe headers). */
  unsubscribeUrl?: string
  /** Comes back in webhooks: use it to find the outbox row. Values must be strings. */
  meta?: Record<string, string>
}

export class ProviderError extends Error {
  readonly status: number
  readonly retryable: boolean
  readonly retryAfterS?: number
  constructor(message: string, status: number, retryable: boolean, retryAfterS?: number) {
    super(message)
    this.status = status; this.retryable = retryable; this.retryAfterS = retryAfterS
  }
}

export async function sendEmail(cfg: EmailitConfig, m: OutgoingEmail): Promise<{ id: string; status: string }> {
  const headers: Record<string, string> = {}
  if (m.unsubscribeUrl) {
    headers['List-Unsubscribe'] = `<${m.unsubscribeUrl}>`
    headers['List-Unsubscribe-Post'] = 'List-Unsubscribe=One-Click'
  }
  const body = {
    from: cfg.from,
    to: [m.to],
    subject: m.subject,
    html: m.html,
    text: m.text,
    ...(cfg.replyTo ? { reply_to: cfg.replyTo } : {}),
    ...(Object.keys(headers).length ? { headers } : {}),
    ...(m.meta ? { meta: m.meta } : {}),
    tracking: false, // no open/click tracking on account and game messages
  }
  const key = m.idempotencyKey.replace(/[^A-Za-z0-9_-]/g, '_').slice(0, 256)
  const res = await (cfg.fetch ?? fetch)(`${cfg.baseUrl ?? 'https://api.emailit.com/v2'}/emails`, {
    method: 'POST',
    headers: { Authorization: `Bearer ${cfg.apiKey}`, 'Content-Type': 'application/json', 'Idempotency-Key': key },
    body: JSON.stringify(body),
    signal: AbortSignal.timeout(15_000),
  })
  const json = (await res.json().catch(() => ({}))) as Record<string, unknown>
  if (res.ok) return { id: String(json.id), status: String(json.status ?? 'accepted') }
  const retryAfter = Number(res.headers.get('retry-after') ?? json.retry_after) || undefined
  const retryable = res.status === 409 || res.status === 429 || res.status >= 500
  // Never include the request (it has the address and content) in the error: it ends up in logs.
  throw new ProviderError(`Emailit ${res.status}: ${String(json.error ?? 'request failed')}`, res.status, retryable, retryAfter)
}

/**
 * Check an Emailit webhook. Signature = hex HMAC-SHA256 of `${timestamp}.${rawBody}`, keyed with the
 * whole secret ("whsec_…"). Pass the raw request body (before JSON parsing). Rejects timestamps older than
 * `toleranceS` (replays). Body is an array of 1–100 events; dedupe on `event_id`.
 */
export function verifyEmailitWebhook(rawBody: string, signature: string | null, timestamp: string | null, secret: string,
  nowS = Math.floor(Date.now() / 1000), toleranceS = 300): boolean {
  if (!signature || !timestamp || !/^\d+$/.test(timestamp)) return false
  if (Math.abs(nowS - Number(timestamp)) > toleranceS) return false
  const expected = createHmac('sha256', secret).update(`${timestamp}.${rawBody}`).digest()
  const given = Buffer.from(signature, 'hex')
  return given.length === expected.length && timingSafeEqual(given, expected)
}

/** What a webhook event means for us. Bounces and complaints stop email to that address. */
export function emailEventAction(type: string): 'delivered' | 'stop-address' | 'failed' | 'ignore' {
  if (type === 'email.delivered') return 'delivered'
  if (type === 'email.bounced' || type === 'email.complained' || type === 'email.suppressed' || type === 'email.unsubscribed') return 'stop-address'
  if (type === 'email.failed' || type === 'email.rejected') return 'failed'
  return 'ignore'
}
