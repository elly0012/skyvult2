/**
 * One entry point for the backend: render a Skyvult template and send it by email (Emailit) or SMS (BMS).
 * The same templates the app previews (frontend/src/notifications/templates.ts) are used here.
 *
 * The caller decides *whether* to send (player prefs, account messages always, quiet hours) and stores the
 * outbox row; this module only renders and delivers, and returns what to log (masked, no secrets).
 */
import { renderEmail, renderSms, type TemplateData, type TemplateId } from '../../frontend/src/notifications/templates.ts'
import { ProviderError, sendEmail, type EmailitConfig } from './emailit.ts'
import { sendSms, type BmsConfig } from './bms.ts'

export interface NotifyConfig { email: EmailitConfig; sms: BmsConfig; appUrl: string }

/** Read the provider settings from the environment. Throws at startup if one is missing. */
export function configFromEnv(env: Record<string, string | undefined> = process.env): NotifyConfig {
  const need = (k: string) => { const v = env[k]; if (!v) throw new Error(`Missing ${k}`); return v }
  return {
    email: { apiKey: need('EMAILIT_API_KEY'), from: need('EMAIL_FROM'), replyTo: env.EMAIL_REPLY_TO || undefined },
    sms: { apiKey: need('BMS_API_KEY'), sender: need('BMS_SENDER_ID') },
    appUrl: need('APP_URL'),
  }
}

export interface Delivery {
  channel: 'email' | 'sms'
  template: TemplateId
  to: string                     // email address or E.164 phone
  data: TemplateData
  /** Stable per event, e.g. `daily-ready:u_123:2026-12-14`. */
  eventKey: string
  unsubscribeUrl?: string        // signed per-user link (non-account email)
}

export interface DeliveryResult {
  status: 'sent' | 'failed'
  providerId?: string
  /** For the outbox: masked address and text with codes/links blanked. */
  log: { to: string; subject?: string; text: string; reason?: string }
  retryable?: boolean
  retryAfterS?: number
}

export async function deliver(cfg: NotifyConfig, d: Delivery): Promise<DeliveryResult> {
  const data = { appUrl: cfg.appUrl, unsubscribeUrl: d.unsubscribeUrl, ...d.data }
  const redact = (s: string) => [data.code, data.link].filter(Boolean).reduce((t, secret) => t.split(secret as string).join('[hidden]'), s)
  try {
    if (d.channel === 'email') {
      const m = renderEmail(d.template, data)
      const r = await sendEmail(cfg.email, {
        to: d.to, subject: m.subject, html: m.html, text: m.text, idempotencyKey: d.eventKey,
        unsubscribeUrl: m.topic === 'account' ? undefined : d.unsubscribeUrl,
        meta: { template: d.template, event: d.eventKey.slice(0, 200) },
      })
      return { status: 'sent', providerId: r.id, log: { to: maskEmail(d.to), subject: m.subject, text: redact(m.text) } }
    }
    const m = renderSms(d.template, data)
    const r = await sendSms(cfg.sms, d.to, m.text, { otp: d.template === 'phone-code' })
    return { status: 'sent', providerId: r.campaignId, log: { to: maskPhone(d.to), text: redact(m.text) } }
  } catch (e) {
    const pe = e instanceof ProviderError ? e : new ProviderError(String((e as Error).message ?? e), 0, true)
    return {
      status: 'failed', retryable: pe.retryable, retryAfterS: pe.retryAfterS,
      log: { to: d.channel === 'email' ? maskEmail(d.to) : maskPhone(d.to), text: '', reason: pe.message },
    }
  }
}

export const maskEmail = (e: string) => e.replace(/^(.)[^@]*(@.*)$/, '$1***$2')
export const maskPhone = (p: string) => `${p.slice(0, 4)} •••• ${p.slice(-3)}`
