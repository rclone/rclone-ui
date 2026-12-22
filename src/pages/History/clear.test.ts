import { beforeEach, describe, expect, it, vi } from 'vitest'
import { coreFailure } from '../../../lib/errors.testing'
import { askWhatToClear, clearAndTell, confirmDeleteTransfer, deleteAndTell } from './clear'

const fake = vi.hoisted(() => ({
    ask: vi.fn(async (_text: string, _o: unknown) => true),
    message: vi.fn(async (_text: string, _o: unknown) => 'Cancel'),
    clearHistory: vi.fn(async (_scope: string) => 0),
    deleteTransfer: vi.fn(async (_id: string) => undefined),
    toastSuccess: vi.fn((_title: string) => undefined),
    reportError: vi.fn(async (_error: unknown, _o: unknown) => undefined),
    steps: [] as string[],
}))

vi.mock('../../../lib/shell', () => ({ ask: fake.ask, message: fake.message }))
vi.mock('../../../lib/transfers', () => ({
    clearHistory: fake.clearHistory,
    deleteTransfer: fake.deleteTransfer,
}))
vi.mock('../../../lib/errors', () => ({ reportError: fake.reportError }))
vi.mock('../../components/toast', () => ({ toastSuccess: fake.toastSuccess }))

beforeEach(() => {
    vi.clearAllMocks()
    fake.steps = []
    fake.toastSuccess.mockImplementation((title: string) => {
        fake.steps.push(`toast ${title}`)
    })
})

describe('askWhatToClear', () => {
    it('offers all or the finished ones, and says that hidden transfers go too', async () => {
        expect(await askWhatToClear()).toBeNull()
        expect(fake.message).toHaveBeenLastCalledWith(
            "“Clear all” deletes the record of every transfer that has ended, including any that the current tab or search hides. “Clear finished only” keeps the ones that failed or were stopped.\n\nThis can't be undone. Your files and the running transfers stay as they are.",
            {
                title: 'What do you want to clear?',
                kind: 'warning',
                destructive: true,
                buttons: { ok: 'Clear all', cancel: 'Cancel', extra: 'Clear finished only' },
            }
        )
        fake.message.mockResolvedValueOnce('Clear all')
        expect(await askWhatToClear()).toBe('all')
        fake.message.mockResolvedValueOnce('Clear finished only')
        expect(await askWhatToClear()).toBe('finished')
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
        expect(await clearAndTell('all', onCleared)).toBe(true)
        expect(fake.clearHistory).toHaveBeenCalledExactlyOnceWith('all')
        expect(fake.steps).toEqual(['refreshed', 'toast Cleared 3 transfers from History'])

        fake.steps = []
        fake.clearHistory.mockResolvedValueOnce(1)
        await clearAndTell('all', onCleared)
        expect(fake.steps).toEqual(['refreshed', 'toast Cleared 1 transfer from History'])
        expect(fake.reportError).not.toHaveBeenCalled()
    })

    it('says so when there was nothing to clear, without showing the list again', async () => {
        fake.clearHistory.mockResolvedValueOnce(0)
        const onCleared = refreshed()
        expect(await clearAndTell('all', onCleared)).toBe(true)
        expect(onCleared).not.toHaveBeenCalled()
        expect(fake.steps).toEqual(['toast History had nothing to clear'])
    })

    it('clears only the finished ones, and says so', async () => {
        fake.clearHistory.mockResolvedValueOnce(2)
        const onCleared = refreshed()
        expect(await clearAndTell('finished', onCleared)).toBe(true)
        expect(fake.clearHistory).toHaveBeenCalledExactlyOnceWith('finished')
        expect(fake.steps).toEqual(['refreshed', 'toast Cleared 2 finished transfers from History'])

        fake.steps = []
        await clearAndTell('finished', onCleared)
        expect(fake.steps).toEqual(['toast History had no finished transfers to clear'])
    })

    it('reports a failure, and neither refreshes nor says it cleared', async () => {
        const failure = coreFailure('internal', 'database is locked')
        fake.clearHistory.mockRejectedValueOnce(failure)
        const onCleared = refreshed()
        expect(await clearAndTell('all', onCleared)).toBe(false)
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
        expect(await clearAndTell('all', onCleared)).toBe(true)
        expect(fake.steps).toEqual(['toast Cleared 2 transfers from History'])
        expect(fake.reportError).not.toHaveBeenCalled()
    })
})

describe('confirmDeleteTransfer', () => {
    it('asks with a destructive question that names the transfer and says the files stay', async () => {
        fake.ask.mockResolvedValueOnce(false)
        expect(await confirmDeleteTransfer(12)).toBe(false)
        fake.ask.mockResolvedValueOnce(true)
        expect(await confirmDeleteTransfer(12)).toBe(true)
        expect(fake.ask).toHaveBeenLastCalledWith(
            "Delete #12 from History? Its record is deleted, and this can't be undone. Your files stay as they are.",
            {
                title: 'Delete from History',
                kind: 'warning',
                destructive: true,
                okLabel: 'Delete',
                cancelLabel: 'Keep it',
            }
        )
    })
})

describe('deleteAndTell', () => {
    it('deletes the transfer, then says so', async () => {
        expect(await deleteAndTell('t-12', 12)).toBe(true)
        expect(fake.deleteTransfer).toHaveBeenCalledWith('t-12')
        expect(fake.steps).toEqual(['toast Deleted #12 from History'])
        expect(fake.reportError).not.toHaveBeenCalled()
    })

    it('reports a failure, and does not say it deleted', async () => {
        const failure = coreFailure('precondition', 'Only a transfer that has ended can be deleted')
        fake.deleteTransfer.mockRejectedValueOnce(failure)
        expect(await deleteAndTell('t-12', 12)).toBe(false)
        expect(fake.reportError).toHaveBeenCalledWith(failure, {
            title: 'Transfer not deleted',
            log: ['[History] not deleted', 't-12'],
        })
        expect(fake.toastSuccess).not.toHaveBeenCalled()
    })
})
