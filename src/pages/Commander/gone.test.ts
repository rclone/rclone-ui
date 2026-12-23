import { expect, test } from 'vitest'
import { goneOf } from './gone'

const answer = (...ids: string[]) => ids.map((id) => ({ transfer: { id } }))

test('a transfer cleared from History after the first answer is gone too', () => {
    const first = goneOf(new Set(), ['a', 'b'], answer('a', 'b'))
    expect([...first]).toEqual([])
    expect([...goneOf(first, ['a', 'b'], answer())]).toEqual(['a', 'b'])
})
