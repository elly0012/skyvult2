import { ArrowLeft } from 'lucide-react'
import { SkyvultLogo } from '../components/Mascot'
import { navigate } from '../hooks'

const CONTACT = 'support@skyvult.com'
const UPDATED = '18 December 2026'

/** Public privacy policy (linked from the sign-in page and Google's consent screen). Keep it true to what the server stores. */
export function Privacy({ signedIn }: { signedIn: boolean }) {
  return (
    <div className="investors legal">
      <header className="investors__bar">
        <SkyvultLogo height={30} />
        <button className="link" onClick={() => navigate(signedIn ? 'play' : '')}><ArrowLeft size={15} /> {signedIn ? 'Back to the game' : 'Play Skyvult'}</button>
      </header>

      <article className="legal__body glass">
        <h1>Privacy policy</h1>
        <p className="muted">Last updated {UPDATED}</p>

        <p>Skyvult is a game about reading fictional charts. It uses virtual points only: there is no real money, nothing to buy and nothing to cash out. This page says what we keep about you, why, and what you can ask us to do with it.</p>

        <h2>What we keep</h2>
        <ul>
          <li><strong>Your account:</strong> your name, email address, the avatar you pick and, if you sign up with a password, a one-way hash of it (never the password itself).</li>
          <li><strong>If you use “Continue with Google”:</strong> we receive your name, email address and Google account ID from Google, and keep the ID to recognise you next time. We ask for nothing else, and we can't see your Google password, contacts, files or mail.</li>
          <li><strong>Your game:</strong> your calls, points, scores, XP, streaks, badges, missions, leagues, tournaments, items and invites.</li>
          <li><strong>Messages you send</strong> in team and community chat, and any reports you make.</li>
          <li><strong>A phone number, only if you add one</strong> for text alerts. You can remove it at any time in your profile.</li>
          <li><strong>When you play:</strong> the times your sessions start and end, so we can see how the game is used and keep it working well. Your country may be shown on leaderboards if you set one.</li>
          <li><strong>Security records:</strong> sign-in sessions, password-reset requests, and the network (IP) address of requests, kept in our server logs and in records of text-message codes sent, to stop abuse such as spam sign-ups.</li>
          <li><strong>If you write to us</strong> through the investors page, the details you send.</li>
        </ul>

        <h2>How we use it</h2>
        <ul>
          <li>To run your account and the game: sign you in, keep your points and show leaderboards.</li>
          <li>To send the emails and texts you choose (for example password resets and alerts). You can change these in your notification settings.</li>
          <li>To keep Skyvult safe and fair, and to understand which parts of the game people enjoy.</li>
        </ul>
        <p>We don't sell your data, we don't show ads, and we don't share your data for advertising.</p>

        <h2>Who else handles it</h2>
        <ul>
          <li><strong>Hetzner</strong> hosts our server and its backups in Finland (EU).</li>
          <li><strong>Our email and text providers</strong> receive your address or number only to deliver messages you asked for.</li>
          <li><strong>Google</strong>, if you choose to sign in with Google.</li>
        </ul>

        <h2>How long we keep it</h2>
        <p>We keep your account and game history while your account exists. When an account is deleted, its data is removed from the live database and drops out of backups as they are replaced.</p>

        <h2>Your choices</h2>
        <p>You can see and edit your profile in the game. To get a copy of your data, correct it or delete your account, email <a href={`mailto:${CONTACT}`}>{CONTACT}</a> from the address on your account and we'll do it within 30 days. If you signed in with Google, you can also remove Skyvult's access at any time in your Google Account settings.</p>

        <h2>Children</h2>
        <p>Skyvult is not meant for children under 13, and we don't knowingly keep their data. If you think a child has signed up, contact us and we'll delete the account.</p>

        <h2>Changes and contact</h2>
        <p>If this policy changes, we'll update the date above. Questions: <a href={`mailto:${CONTACT}`}>{CONTACT}</a>.</p>
      </article>
    </div>
  )
}
