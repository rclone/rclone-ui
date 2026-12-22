import { plural, t } from '@lingui/core/macro'
import { reportError } from '../../../lib/errors'
import { ask } from '../../../lib/shell'
import { clearHistory, deleteTransfer } from '../../../lib/transfers'
import { toastSuccess } from '../../components/toast'

/** Asks before the history is cleared. Resolves true when the user chose to clear it. */
export function confirmClearHistory(): Promise<boolean> {
    return ask(
        t`Clear the history? The record of each transfer that has ended is deleted, and this can't be undone. Your files stay as they are, and so do the running transfers.`,
        {
            title: t`Clear history`,
            kind: 'warning',
            destructive: true,
            okLabel: t`Clear history`,
            cancelLabel: t`Keep it`,
        }
    )
}

/**
 * Deletes the record of every transfer that has ended, waits for onCleared to show the list
 * again, then says how many it deleted. When it deleted none, the list has nothing new to show,
 * and onCleared isn't called. A failure is reported in a dialog. Resolves true when the history
 * was cleared.
 */
export async function clearAndTell(onCleared: () => Promise<void>): Promise<boolean> {
    let cleared: number
    try {
        cleared = await clearHistory()
    } catch (error) {
        await reportError(error, { title: t`History not cleared`, log: ['[History] not cleared'] })
        return false
    }
    // The list shows its own failure to load. The history was cleared all the same.
    if (cleared > 0) await onCleared().catch(() => undefined)
    toastSuccess(
        cleared > 0
            ? plural(cleared, {
                  one: 'Cleared # transfer from History',
                  other: 'Cleared # transfers from History',
              })
            : t`History had nothing to clear`
    )
    return true
}

/** Asks before one transfer is deleted from History. Resolves true when the user chose to. */
export function confirmDeleteTransfer(seq: number): Promise<boolean> {
    return ask(
        t`Delete #${seq} from History? Its record is deleted, and this can't be undone. Your files stay as they are.`,
        {
            title: t`Delete from History`,
            kind: 'warning',
            destructive: true,
            okLabel: t`Delete`,
            cancelLabel: t`Keep it`,
        }
    )
}

/**
 * Deletes the record of one transfer that has ended, then says so. A failure is reported in a
 * dialog. Resolves true when it was deleted.
 */
export async function deleteAndTell(id: string, seq: number): Promise<boolean> {
    try {
        await deleteTransfer(id)
    } catch (error) {
        await reportError(error, {
            title: t`Transfer not deleted`,
            log: ['[History] not deleted', id],
        })
        return false
    }
    toastSuccess(t`Deleted #${seq} from History`)
    return true
}
