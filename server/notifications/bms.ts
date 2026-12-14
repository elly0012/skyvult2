/**
 * BMS Africa SMS (https://developer.bms.africa/, OpenAPI: developer.bms.africa/openapi15.yaml).
 * BMS runs on mNotify: the API host is api.mnotify.com.
 *
 * POST https://api.mnotify.com/api/sms/quick?key=KEY
 *   { recipient: string[], sender: string (≤ 11 chars, registered), message, is_schedule: false, schedule_date: "",
 *     sms_type?: "otp" }   → { status: "success", code: "2000", summary: { _id, total_sent, total_rejected,
 *     international_dropped, credit_used, credit_left } }
 *
 * - Quick SMS only reaches Ghana, Senegal, Côte d'Ivoire and the account's own country; other numbers are
 *   dropped (counted in `international_dropped`), and 422 if none are local. International needs an approved
 *   template (separate endpoint, not used here).
 * - `sms_type: "otp"` uses the OTP route (extra 0.035 per campaign): only for phone codes.
 * - The key travels in the URL: never log request URLs.
 * Server only: the key must never reach the browser.
 */
import { ProviderError } from './emailit.ts'

export interface BmsConfig {
  apiKey: string            // BMS_API_KEY (app.bms.africa → Settings → Developer)
  sender: string            // BMS_SENDER_ID, registered and approved, ≤ 11 chars: "Skyvult"
  baseUrl?: string          // default https://api.mnotify.com/api
  fetch?: typeof fetch      // for tests
}

/** Country codes Quick SMS delivers to. Add the account's own country here if it is not one of these. */
export const SMS_COUNTRIES: Record<string, string> = { '233': 'Ghana', '221': 'Senegal', '225': "Côte d'Ivoire" }

/** "+233241234567" → "233241234567" if we can text it, else null. */
export function toBmsNumber(e164: string): string | null {
  const m = /^\+(\d{8,15})$/.exec(e164.trim())
  if (!m) return null
  return Object.keys(SMS_COUNTRIES).some(cc => m[1].startsWith(cc)) ? m[1] : null
}

export async function sendSms(cfg: BmsConfig, to: string, text: string, opts: { otp?: boolean } = {}):
  Promise<{ campaignId: string; creditLeft: number | null }> {
  if (cfg.sender.length > 11) throw new ProviderError('BMS sender ID is longer than 11 characters', 400, false)
  const number = toBmsNumber(to)
  if (!number) throw new ProviderError('We can only text numbers in Ghana, Senegal and Côte d\'Ivoire for now', 422, false)
  const res = await (cfg.fetch ?? fetch)(`${cfg.baseUrl ?? 'https://api.mnotify.com/api'}/sms/quick?key=${encodeURIComponent(cfg.apiKey)}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify({
      recipient: [number], sender: cfg.sender, message: text, is_schedule: false, schedule_date: '',
      ...(opts.otp ? { sms_type: 'otp' } : {}),
    }),
    signal: AbortSignal.timeout(15_000),
  })
  const json = (await res.json().catch(() => ({}))) as { status?: string; code?: string; message?: string; summary?: Record<string, unknown> }
  const s = json.summary ?? {}
  if (res.ok && json.status === 'success' && Number(s.total_sent ?? 1) > 0) {
    return { campaignId: String(s._id ?? ''), creditLeft: s.credit_left == null ? null : Number(s.credit_left) }
  }
  const retryable = res.status === 429 || res.status >= 500
  // The message from BMS only; never the URL (it holds the key) or the phone number.
  throw new ProviderError(`BMS ${res.status} ${json.code ?? ''}: ${json.message ?? 'not sent'}`.trim(), res.status || 502, retryable)
}

/** SMS credit left, for the admin overview and a low-balance alert. */
export async function smsBalance(cfg: BmsConfig): Promise<{ balance: number; bonus: number }> {
  const res = await (cfg.fetch ?? fetch)(`${cfg.baseUrl ?? 'https://api.mnotify.com/api'}/balance/sms?key=${encodeURIComponent(cfg.apiKey)}`,
    { signal: AbortSignal.timeout(10_000) })
  const json = (await res.json().catch(() => ({}))) as { status?: string; balance?: number; bonus?: number }
  if (!res.ok || json.status !== 'success') throw new ProviderError(`BMS balance ${res.status}`, res.status || 502, res.status >= 500)
  return { balance: Number(json.balance ?? 0), bonus: Number(json.bonus ?? 0) }
}
