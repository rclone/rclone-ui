import { beforeEach, describe, expect, it, vi } from 'vitest'
import { coreFailure } from '../../../lib/errors.testing'
import { clearAndTell, confirmClearHistory } from './clear'

const fake = vi.hoisted(() => ({
    ask: vi.fn(async (_text: string, _o: unknown) => true),
    clearHistory: vi.fn(async () => 0),
    toastSuccess: vi.fn((_title: string) => undefined),
    reportError: vi.fn(async (_error: unknown, _o: unknown) => undefined),
    steps: [] as string[],
}))

vi.mock('../../../lib/shell', () => ({ ask: fake.ask }))
vi.mock('../../../lib/transfers', () => ({ clearHistory: fake.clearHistory }))
vi.mock('../../../lib/errors', () => ({ reportError: fake.reportError }))
vi.mock('../../components/toast', () => ({ toastSuccess: fake.toastSuccess }))

beforeEach(() => {
    vi.clearAllMocks()
    fake.steps = []
    fake.toastSuccess.mockImplementation((title: string) => {
        fake.steps.push(`toast ${title}`)
    })
})

describe('confirmClearHistory', () => {
    it('asks with a destructive question that says what stays', async () => {
        fake.ask.mockResolvedValueOnce(false)
        expect(await confirmClearHistory()).toBe(false)
        fake.ask.mockResolvedValueOnce(true)
        expect(await confirmClearHistory()).toBe(true)
        expect(fake.ask).toHaveBeenLastCalledWith(
            "Clear the history? Each transfer that has ended is removed, with its files and errors, and this can't be undone. Running transfers stay.",
            {
                title: 'Clear history',
                kind: 'warning',
                destructive: true,
                okLabel: 'Clear history',
                cancelLabel: 'Keep it',
            }
        )
    })
})

describe('clearAndTell', () => {
    const refreshed = () => {
        const onCleared = vi.fn(async () => {
            fake.steps.push('refreshed')
        })
        return onCleared
    }

    it('shows the list again, then says how many it cleared', async () => {
        fake.clearHistory.mockResolvedValueOnce(3)
        const onCleared = refreshed()
        expect(await clearAndTell(onCleared)).toBe(true)
        expect(fake.clearHistory).toHaveBeenCalledOnce()
        expect(fake.steps).toEqual(['refreshed', 'toast Cleared 3 transfers from History'])

        fake.steps = []
        fake.clearHistory.mockResolvedValueOnce(1)
        await clearAndTell(onCleared)
        expect(fake.steps).toEqual(['refreshed', 'toast Cleared 1 transfer from History'])
        expect(fake.reportError).not.toHaveBeenCalled()
    })

    it('says so when there was nothing to clear', async () => {
        fake.clearHistory.mockResolvedValueOnce(0)
        expect(await clearAndTell(refreshed())).toBe(true)
        expect(fake.steps).toEqual(['refreshed', 'toast History had nothing to clear'])
    })

    it('reports a failure, and neither refreshes nor says it cleared', async () => {
        const failure = coreFailure('internal', 'database is locked')
        fake.clearHistory.mockRejectedValueOnce(failure)
        const onCleared = refreshed()
        expect(await clearAndTell(onCleared)).toBe(false)
        expect(fake.reportError).toHaveBeenCalledWith(failure, {
            title: 'History not cleared',
            log: ['[History] not cleared'],
        })
        expect(onCleared).not.toHaveBeenCalled()
        expect(fake.toastSuccess).not.toHaveBeenCalled()
    })

    it('still says it cleared when the list fails to load again', async () => {
        fake.clearHistory.mockResolvedValueOnce(2)
        const onCleared = vi.fn(async () => {
            throw new Error('the core is away')
        })
        expect(await clearAndTell(onCleared)).toBe(true)
        expect(fake.steps).toEqual(['toast Cleared 2 transfers from History'])
        expect(fake.reportError).not.toHaveBeenCalled()
    })
})
