/**
 * Content for the public investor page (#/investors).
 *
 * EVERY NUMBER AND NAME BELOW IS A PLACEHOLDER. Replace them with real, verifiable figures before
 * sharing the page. While `placeholder` is true, the page shows a "sample figures" banner.
 */
export const investors = {
  placeholder: true,

  headline: 'The social way to call the chart.',
  pitch:
    'Skyvult is a free-to-play prediction game. Players call whether fictional charts go up or down in rounds that last ' +
    'under half a minute, compete in rooms and tournaments with friends, and win badges. No money changes hands: it is ' +
    'built as a game first, not a trading app.',

  traction: [
    { label: 'Registered players', value: '—', note: 'replace' },
    { label: 'Weekly active', value: '—', note: 'replace' },
    { label: 'Rounds played', value: '—', note: 'replace' },
    { label: 'Day-7 retention', value: '—', note: 'replace' },
  ],

  why: [
    { title: 'Fast loops', text: 'A round is 26 seconds: pick, watch, reveal. Easy to start, hard to put down.' },
    { title: 'Social by design', text: 'Rooms, tournaments, leaderboards and invites turn a solo guess into a shared moment.' },
    { title: 'Safe by default', text: 'Fictional charts and free points with no cash value keep it a game, not gambling or trading.' },
  ],

  roadmap: [
    { when: 'Now', title: 'Public demo', text: 'Rooms, tournaments, wallet, invites, team chat.' },
    { when: 'Next', title: 'Friend rooms', text: 'Private rooms with your own invite link and room chat.' },
    { when: 'Later', title: 'Seasons & creators', text: 'Seasonal ladders, cosmetic collections, community-hosted cups.' },
  ],

  team: [
    { name: 'Founder name', role: 'Founder · Product', avatar: 'avatars-owl' },
    { name: 'Team member', role: 'Engineering', avatar: 'avatars-fox' },
    { name: 'Team member', role: 'Design', avatar: 'avatars-cat' },
  ],
} as const
