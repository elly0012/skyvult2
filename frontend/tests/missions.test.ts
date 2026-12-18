import { test } from 'node:test'
import assert from 'node:assert/strict'
import { missionsFor, towardFar } from '../src/game/missions.ts'

test('rotation matches the server (day 20000 is pair 20000 % 6 = 2: middle, run)', () => {
  assert.deepEqual(missionsFor(20000).map(m => m.id), ['calls', 'middle', 'run'])
  assert.deepEqual(missionsFor(20001).map(m => m.id), ['calls', 'right', 'crowd'])
})

test('toward the middle only counts when the chart is far from it', () => {
  assert.equal(towardFar('up', 98, 100, 0.35), true)    // 2 below, far is 1.435
  assert.equal(towardFar('up', 99, 100, 0.35), false)
  assert.equal(towardFar('down', 98, 100, 0.35), false) // away from the middle
  assert.equal(towardFar('pass', 90, 100, 0.35), false)
})
