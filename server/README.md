# Skyvult server (in progress)

The backend is not built yet. This folder holds the parts that are ready for it.

## notifications/
Email through **Emailit** and SMS through **BMS Africa**, using the same templates the app previews
(`frontend/src/notifications/templates.ts`). No packages: Node 22.6+ runs it directly.

- `emailit.ts`: `sendEmail()` (POST https://api.emailit.com/v2/emails), `verifyEmailitWebhook()`, `emailEventAction()`
- `bms.ts`: `sendSms()` (POST https://api.mnotify.com/api/sms/quick), `smsBalance()`, `toBmsNumber()`
- `notify.ts`: `deliver()` renders a template, sends it, and returns a masked, secret-free log line; `configFromEnv()`
- `npm test`: unit tests with a fake network (nothing is sent)

Setup: copy `.env.example` to `.env` on the server and fill it in. See "Notifications" in `frontend/API.md`
for when each message is sent and the rules the server must keep.

### Before going live
1. Emailit: verify the sending domain (SPF, DKIM, DMARC); create a "sending" key limited to that domain;
   add a webhook to `/api/webhooks/emailit` for `email.bounced`, `email.complained`, `email.delivered`.
2. BMS: register the sender ID "Skyvult" and wait for approval (an OTP sender ID too, if BMS requires one for `sms_type: "otp"`).
3. Send one real test of each (Admin → Notifications → Send me a test) to your own address and phone,
   and confirm BMS accepts numbers in the `233XXXXXXXXX` form (its docs show `0241234567` in examples and `233…` in reports).
