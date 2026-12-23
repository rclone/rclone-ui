import { beforeEach, describe, expect, it, vi } from 'vitest'
import { coreFailure } from '../../../lib/errors.testing'
import { askWhatToClear, confirmDeleteTransfer, deleteAndTell } from './clear'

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
