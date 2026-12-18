import { test } from 'node:test'
import assert from 'node:assert/strict'
import { breakEven, winPays } from '../src/game/odds.ts'

test('a win pays 1 + other side ÷ your side, rounded down like the server', () => {
  assert.deepEqual(winPays(1, 10, 10, false), { multiple: 2, gain: 1 })
  assert.deepEqual(winPays(1, 61, 39, false), { multiple: 1.63, gain: 0.63 }) // 39/61 = 0.639… → 0.63
  assert.deepEqual(winPays(0.6, 3, 1, false), { multiple: 1.33, gain: 0.2 })  // 60/3 = 20 hundredths
  assert.deepEqual(winPays(2.5, 4, 0, false), { multiple: 1, gain: 0 })       // nobody to win from
})

test('joining counts you on your side', () => {
  assert.deepEqual(winPays(1, 0, 5, true), { multiple: 6, gain: 5 })
  assert.deepEqual(winPays(1, 4, 5, true), { multiple: 2, gain: 1 })
  assert.deepEqual(winPays(1, 0, 0, true), { multiple: 1, gain: 0 })
})

test('break-even accuracy is your side’s share', () => {
  assert.equal(breakEven(61, 39), 0.61)
  assert.equal(breakEven(0, 0), 0.5)
})
