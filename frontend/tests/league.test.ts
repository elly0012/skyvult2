import { test } from 'node:test'
import assert from 'node:assert/strict'
import { leagueMoves, leagueScore, leagueWeek, leagueWeekStart, rankLeague } from '../src/game/league.ts'

test('weeks start on Monday 00:00 GMT', () => {
  const mon = Date.UTC(2026, 11, 14)
  const w = leagueWeek(mon)
  assert.equal(leagueWeekStart(w), mon)
  assert.equal(leagueWeek(mon - 1), w - 1)
})

test('score: calling well beats calling a lot', () => {
  assert.ok(leagueScore(12, 20) > leagueScore(55, 100))
  assert.ok(leagueScore(70, 100) > leagueScore(3, 3))
  assert.deepEqual(leagueMoves(30), { up: 5, down: 5 })
  assert.deepEqual(leagueMoves(3), { up: 1, down: 0 })
})

test('promotion needs enough calls; Bronze never moves down', () => {
  const rows = rankLeague([
    { userId: 'a', calls: 5, right: 5, joined: 1 },
    { userId: 'b', calls: 25, right: 13, joined: 2 },
    { userId: 'c', calls: 30, right: 10, joined: 3 },
    { userId: 'd', calls: 30, right: 11, joined: 4 },
    { userId: 'e', calls: 30, right: 12, joined: 5 },
    { userId: 'f', calls: 30, right: 14, joined: 6 },
  ], 0)
  assert.equal(rows[0].userId, 'a')
  assert.equal(rows[0].zone, 'stay')
  assert.equal(rows[5].zone, 'stay')
  assert.equal(rankLeague(rows, 1)[5].zone, 'down')
})
