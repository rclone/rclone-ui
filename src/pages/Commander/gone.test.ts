import { expect, test } from 'vitest'
import { goneOf } from './gone'

const answer = (...ids: string[]) => ids.map((id) => ({ transfer: { id } }))
const none: ReadonlySet<string> = new Set()

test('a transfer that the first answer lacks is gone', () => {
    expect([...goneOf(none, ['a', 'b'], answer('b'))]).toEqual(['a'])
})

test('a transfer cleared from History later is gone too', () => {
    const first = goneOf(none, ['a', 'b'], answer('a', 'b'))
    expect(first).toBe(none)
    expect([...goneOf(first, ['a', 'b'], answer())]).toEqual(['a', 'b'])
})

test('nothing changes while the answer is on its way, or when nothing new is gone', () => {
    const held = new Set(['a'])
    expect(goneOf(held, ['a', 'b'], undefined)).toBe(held)
    expect(goneOf(held, ['a', 'b'], answer('b'))).toBe(held)
})
