import { Select, SelectItem } from '@heroui/react'
import { t } from '@lingui/core/macro'
import { useQueryClient } from '@tanstack/react-query'
import { useId, useRef, useState } from 'react'
import { coreKey } from '../../../lib/core/query'
import { reportError } from '../../../lib/errors'
import { formatNumber } from '../../../lib/format'
import { updateSettings, useSettings } from '../../../lib/settings'
import { confirmKeepFewer, keepChoices, keptOf } from './historyKeep'
import { SettingRow, SettingsGroup } from './SettingsGroup'
import { SECTIONS } from './sections'

export default function HistoryGroup() {
    const { settings } = useSettings()
    const queryClient = useQueryClient()
    const titleId = useId()
    const saved = keptOf(settings?.transfers.keepEnded)
    const busy = useRef(false)
    const [saving, setSaving] = useState(false)

    const choose = async (next: number) => {
        // One change at a time: a second one while the first asks or saves would ask twice.
        if (busy.current || !settings || next === saved) return
        busy.current = true
        try {
            if (next < saved && !(await confirmKeepFewer(next))) return
            setSaving(true)
            const result = await updateSettings({ keepEnded: next })
            queryClient.setQueryData(coreKey('settings', 'Get'), result.settings)
        } catch (error) {
            await reportError(error, {
                title: t`Settings not saved`,
                log: ['[Settings] the transfers History keeps not saved'],
            })
        } finally {
            busy.current = false
            setSaving(false)
        }
    }

    return (
        <SettingsGroup id="history" {...SECTIONS.history}>
            <SettingRow
                title={t`Transfers to keep`}
                titleId={titleId}
                description={t`History keeps the transfers that ended last, up to this number, and deletes the oldest as new ones end. Running transfers always stay.`}
            >
                <Select
                    aria-labelledby={titleId}
                    size="sm"
                    className="w-32"
                    selectedKeys={[String(saved)]}
                    disallowEmptySelection={true}
                    // Before the settings are read, a choice would be weighed against the default.
                    isDisabled={saving || !settings}
                    onSelectionChange={(keys) => {
                        const picked = [...keys][0]
                        if (picked !== undefined) choose(Number(picked))
                    }}
                >
                    {keepChoices(saved).map((n) => (
                        <SelectItem key={String(n)}>{formatNumber(n)}</SelectItem>
                    ))}
                </Select>
            </SettingRow>
        </SettingsGroup>
    )
}
