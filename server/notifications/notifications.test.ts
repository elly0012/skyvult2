// node --test server/notifications/   (Node 22.6+ runs TypeScript directly). No network: fetch is faked.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createHmac } from 'node:crypto'
import { sendEmail, verifyEmailitWebhook, emailEventAction } from './emailit.ts'
import { sendSms, toBmsNumber, smsBalance } from './bms.ts'
import { deliver, configFromEnv } from './notify.ts'

type Call = { url: string; init: RequestInit }
function fakeFetch(status: number, body: unknown, headers: Record<string, string> = {}) {
  const calls: Call[] = []
  const f = (async (url: string, init: RequestInit) => {
    calls.push({ url: String(url), init })
    return new Response(JSON.stringify(body), { status, headers: { 'content-type': 'application/json', ...headers } })
  }) as unknown as typeof fetch
  return { f, calls }
}
const email = (f: typeof fetch) => ({ apiKey: 'secret_test', from: 'Skyvult <hello@mail.skyvult.com>', fetch: f })
const sms = (f: typeof fetch) => ({ apiKey: 'k3y/with?chars', sender: 'Skyvult', fetch: f })

test('Emailit: request shape matches the v2 API', async () => {
  const { f, calls } = fakeFetch(200, { object: 'email', id: 'em_1', status: 'accepted' })
  const r = await sendEmail(email(f), { to: 'kofi@example.com', subject: 'Hi', html: '<p>Hi</p>', text: 'Hi', idempotencyKey: 'welcome:u1', unsubscribeUrl: 'https://skyvult.com/u/t', meta: { template: 'welcome' } })
  assert.deepEqual(r, { id: 'em_1', status: 'accepted' })
  const { url, init } = calls[0]
  assert.equal(url, 'https://api.emailit.com/v2/emails')
  const h = init.headers as Record<string, string>
  assert.equal(h.Authorization, 'Bearer secret_test')
  assert.equal(h['Idempotency-Key'], 'welcome_u1')
  const body = JSON.parse(String(init.body))
  assert.deepEqual(body.to, ['kofi@example.com'])
  assert.equal(body.headers['List-Unsubscribe'], '<https://skyvult.com/u/t>')
  assert.equal(body.headers['List-Unsubscribe-Post'], 'List-Unsubscribe=One-Click')
  assert.equal(body.tracking, false)
})

test('Emailit: 429 is retryable with retry-after; 422 is not; errors carry no content', async () => {
  const a = fakeFetch(429, { error: 'Rate limit exceeded', retry_after: 1 }, { 'retry-after': '1' })
  await assert.rejects(sendEmail(email(a.f), { to: 'kofi@example.com', subject: 's', html: 'h', text: 't', idempotencyKey: 'k' }),
    (e: any) => e.retryable === true && e.retryAfterS === 1 && !/kofi/.test(e.message))
  const b = fakeFetch(422, { error: 'Validation failed' })
  await assert.rejects(sendEmail(email(b.f), { to: 'x@example.com', subject: 's', html: 'h', text: 't', idempotencyKey: 'k' }), (e: any) => e.retryable === false)
})

test('Emailit webhook signature: valid, tampered, stale', () => {
  const secret = 'whsec_abc', ts = '1765700000', body = '[{"event_id":"evt_1","type":"email.bounced"}]'
  const sig = createHmac('sha256', secret).update(`${ts}.${body}`).digest('hex')
  assert.equal(verifyEmailitWebhook(body, sig, ts, secret, 1765700010), true)
  assert.equal(verifyEmailitWebhook(body + ' ', sig, ts, secret, 1765700010), false)
  assert.equal(verifyEmailitWebhook(body, sig, ts, secret, 1765700000 + 3600), false)
  assert.equal(verifyEmailitWebhook(body, null, ts, secret), false)
  assert.equal(emailEventAction('email.complained'), 'stop-address')
})

test('BMS: numbers we can text', () => {
  assert.equal(toBmsNumber('+233241234567'), '233241234567')
  assert.equal(toBmsNumber('+221771234567'), '221771234567')
  assert.equal(toBmsNumber('+2250712345678'), '2250712345678')
  assert.equal(toBmsNumber('+447700900123'), null) // UK: needs an international template
  assert.equal(toBmsNumber('0241234567'), null)
})

test('BMS: quick SMS request shape; OTP only for codes; key encoded, not in errors', async () => {
  const { f, calls } = fakeFetch(200, { status: 'success', code: '2000', summary: { _id: 'C1', total_sent: 1, credit_left: 99 } })
  const r = await sendSms(sms(f), '+233241234567', '123456 is your Skyvult code', { otp: true })
  assert.deepEqual(r, { campaignId: 'C1', creditLeft: 99 })
  assert.equal(calls[0].url, 'https://api.mnotify.com/api/sms/quick?key=k3y%2Fwith%3Fchars')
  const body = JSON.parse(String(calls[0].init.body))
  assert.deepEqual(body, { recipient: ['233241234567'], sender: 'Skyvult', message: '123456 is your Skyvult code', is_schedule: false, schedule_date: '', sms_type: 'otp' })
  await sendSms(sms(f), '+233241234567', 'hello')
  assert.equal('sms_type' in JSON.parse(String(calls[1].init.body)), false)

  const bad = fakeFetch(422, { status: 'error', code: '4220', message: 'No local recipients' })
  await assert.rejects(sendSms(sms(bad.f), '+233241234567', 'x'), (e: any) => !e.message.includes('k3y') && !e.message.includes('241234567') && e.retryable === false)
  await assert.rejects(sendSms(sms(f), '+447700900123', 'x'), /Ghana/)
  await assert.rejects(sendSms({ ...sms(f), sender: 'SkyvultGames!' }, '+233241234567', 'x'), /11 characters/)
})

test('BMS: a 200 that sent nothing is a failure', async () => {
  const { f } = fakeFetch(200, { status: 'success', code: '2000', summary: { _id: 'C2', total_sent: 0, total_rejected: 1 } })
  await assert.rejects(sendSms(sms(f), '+233241234567', 'x'))
})

test('BMS: balance', async () => {
  const { f } = fakeFetch(200, { status: 'success', balance: 1000, bonus: 471 })
  assert.deepEqual(await smsBalance(sms(f)), { balance: 1000, bonus: 471 })
})

test('deliver(): renders the real templates, logs masked and redacted', async () => {
  const e = fakeFetch(200, { id: 'em_9', status: 'accepted' })
  const s = fakeFetch(200, { status: 'success', code: '2000', summary: { _id: 'C9', total_sent: 1 } })
  const cfg = { email: email(e.f), sms: sms(s.f), appUrl: 'https://skyvult.com' }
  const r1 = await deliver(cfg, { channel: 'email', template: 'password-reset', to: 'kofi@example.com', data: { name: 'Kofi', link: 'https://skyvult.com/reset#tok123' }, eventKey: 'reset:u1:1' })
  assert.equal(r1.status, 'sent'); assert.equal(r1.log.to, 'k***@example.com')
  assert.ok(!r1.log.text.includes('tok123'), 'reset link hidden in the log')
  const sent = JSON.parse(String(e.calls[0].init.body))
  assert.match(sent.subject, /Reset your Skyvult password/)
  assert.ok(sent.html.includes('tok123'), 'the real email still has the link')
  assert.equal(sent.headers, undefined, 'account email: no unsubscribe header')

  const r2 = await deliver(cfg, { channel: 'sms', template: 'phone-code', to: '+233241234567', data: { code: '482915' }, eventKey: 'code:u1:1' })
  assert.equal(r2.status, 'sent'); assert.equal(r2.log.to, '+233 •••• 567'); assert.ok(!r2.log.text.includes('482915'))
  assert.equal(JSON.parse(String(s.calls[0].init.body)).sms_type, 'otp')

  const r3 = await deliver(cfg, { channel: 'sms', template: 'daily-ready', to: '+447700900123', data: {}, eventKey: 'd:u1' })
  assert.equal(r3.status, 'failed'); assert.equal(r3.retryable, false)
})

test('config: missing env fails fast', () => {
  assert.throws(() => configFromEnv({}), /EMAILIT_API_KEY/)
})
