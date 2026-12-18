import { test } from 'node:test'
import assert from 'node:assert/strict'
import { levelOf } from '../src/game/xp.ts'

test('levels match the server curve (50·n^1.5 per level)', () => {
  assert.deepEqual(levelOf(0), { level: 1, into: 0, need: 50 })
  assert.deepEqual(levelOf(49), { level: 1, into: 49, need: 50 })
  assert.deepEqual(levelOf(50), { level: 2, into: 0, need: 141 })
  assert.deepEqual(levelOf(450), { level: 3, into: 259, need: 260 })
  assert.deepEqual(levelOf(451), { level: 4, into: 0, need: 400 })
})
