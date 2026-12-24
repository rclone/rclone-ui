import { beforeEach, describe, expect, it, vi } from 'vitest'
import { confirmKeepFewer, DEFAULT_KEEP, KEEP_CHOICES, keepChoices, keptOf } from './historyKeep'

const fake = vi.hoisted(() => ({ ask: vi.fn(async (_text: string, _o: unknown) => true) }))

vi.mock('../../../lib/shell', () => ({ ask: fake.ask }))

beforeEach(() => vi.clearAllMocks())

describe('keepChoices', () => {
    it('offers 100 to 5,000, the bounds the core takes', () => {
        expect(KEEP_CHOICES).toEqual([100, 500, 1000, 2000, 5000])
        expect(keepChoices(500)).toEqual([100, 500, 1000, 2000, 5000])
    })

    it('shows a saved number that is not a choice among them, in order', () => {
        expect(keepChoices(750)).toEqual([100, 500, 750, 1000, 2000, 5000])
        expect(KEEP_CHOICES).toHaveLength(5)
    })
})

describe('keptOf', () => {
    it('is the saved number, or 500 before the settings are read', () => {
        expect(DEFAULT_KEEP).toBe(500)
        expect(keptOf(2000)).toBe(2000)
        expect(keptOf(undefined)).toBe(500)
        expect(keptOf(0)).toBe(500)
    })
})

describe('confirmKeepFewer', () => {
    it('asks with a destructive question that says what goes and what stays', async () => {
        fake.ask.mockResolvedValueOnce(false)
        expect(await confirmKeepFewer(1000)).toBe(false)
        expect(fake.ask).toHaveBeenLastCalledWith(
            "Keep only the latest 1,000 transfers? The older ones that have ended are deleted from History now, and this can't be undone. Your files stay as they are.",
            {
                title: 'Keep fewer transfers',
                kind: 'warning',
                destructive: true,
                okLabel: 'Keep 1,000',
                cancelLabel: 'Cancel',
            }
        )
        expect(await confirmKeepFewer(100)).toBe(true)
    })
})
