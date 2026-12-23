import { plural, t } from '@lingui/core/macro'
import { reportError } from '../../../lib/errors'
import { ask, message } from '../../../lib/shell'
import { type ClearScope, clearHistory, deleteTransfer } from '../../../lib/transfers'
import { toastSuccess } from '../../components/toast'

/**
 * Asks what to clear from the history. The list may show only some of it, so the question says that
 * the tab and the search don't limit a clear. Resolves null when the user cancelled.
 */
export async function askWhatToClear(): Promise<ClearScope | null> {
    const all = t({ message: 'Clear all', comment: 'Button: clears all of History.' })
    const finished = t({
        message: 'Clear finished only',
        comment: 'Button: clears the finished transfers from History, and keeps the failed ones.',
    })
    const chosen = await message(
        t`“${all}” deletes the record of every transfer that has ended, including any that the current tab or search hides. “${finished}” keeps the ones that failed or were stopped.\n\nThis can't be undone. Your files and the running transfers stay as they are.`,
        {
            title: t`What do you want to clear?`,
            kind: 'warning',
            destructive: true,
            buttons: { ok: all, cancel: t`Cancel`, extra: finished },
        }
    )
    if (chosen === all) return 'all'
    return chosen === finished ? 'finished' : null
}

/**
 * Deletes the record of the ended transfers in scope, then says how many it deleted. A failure is
 * reported in a dialog.
 */
export async function clearAndTell(scope: ClearScope): Promise<void> {
    let cleared: number
    try {
        cleared = await clearHistory(scope)
    } catch (error) {
        await reportError(error, { title: t`History not cleared`, log: ['[History] not cleared'] })
        return
    }
    toastSuccess(clearedLine(scope, cleared))
}

function clearedLine(scope: ClearScope, cleared: number): string {
    if (scope === 'finished') {
        return cleared > 0
            ? plural(cleared, {
                  one: 'Cleared # finished transfer from History',
                  other: 'Cleared # finished transfers from History',
              })
            : t`History had no finished transfers to clear`
    }
    return cleared > 0
        ? plural(cleared, {
              one: 'Cleared # transfer from History',
              other: 'Cleared # transfers from History',
          })
        : t`History had nothing to clear`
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
