import { t } from '@lingui/core/macro'
import { formatNumber } from '../../../lib/format'
import { ask } from '../../../lib/shell'

/** How many ended transfers History can keep. The core takes 100 to 5,000 (settings.MaxKeepEnded). */
export const KEEP_CHOICES: readonly number[] = [100, 500, 1000, 2000, 5000]
export const DEFAULT_KEEP = 500

/** The choices, with the saved number among them when it is another one, set some other way. */
export function keepChoices(saved: number): number[] {
    return KEEP_CHOICES.includes(saved)
        ? [...KEEP_CHOICES]
        : [...KEEP_CHOICES, saved].sort((a, b) => a - b)
}

/** The saved number, or the default when the settings are not read yet. */
export function keptOf(saved: number | undefined): number {
    return saved && saved > 0 ? saved : DEFAULT_KEEP
}

/** Asks before History keeps fewer transfers, which deletes the older ones at once. */
export function confirmKeepFewer(n: number): Promise<boolean> {
    const shown = formatNumber(n)
    return ask(
        t`Keep only the latest ${shown} transfers? The older ones that have ended are deleted from History now, and this can't be undone. Your files stay as they are.`,
        {
            title: t`Keep fewer transfers`,
            kind: 'warning',
            destructive: true,
            okLabel: t({ message: `Keep ${shown}`, comment: 'Button: keeps this many transfers.' }),
            cancelLabel: t`Cancel`,
        }
    )
}
