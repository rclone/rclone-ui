import { plural, t } from '@lingui/core/macro'
import { reportError } from '../../../lib/errors'
import { ask } from '../../../lib/shell'
import { clearHistory } from '../../../lib/transfers'
import { toastSuccess } from '../../components/toast'

/** Asks before the history is cleared. Resolves true when the user chose to clear it. */
export function confirmClearHistory(): Promise<boolean> {
    return ask(
        t`Clear the history? Each transfer that has ended is removed, with its files and errors, and this can't be undone. Running transfers stay.`,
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
 * again, then says how many it deleted. A failure is reported in a dialog. Resolves true when the
 * history was cleared.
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
    await onCleared().catch(() => undefined)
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
