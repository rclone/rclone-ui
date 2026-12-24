import { useCallback } from 'react'
import { currentHost, type Host, parsePath } from '../../lib/paths'
import { usePref } from '../../lib/prefs'
import { useRemotes } from '../../lib/remotes'
import { parentListingOf } from './navigator/listingKey'
import type { AllowedKey, SelectItem } from './navigator/types'
import { panelFolder, unknownRemote } from './navigator/utils'

export type PlaceKind = 'source' | 'destination'

const PREF = { source: 'lastSourceFolder', destination: 'lastDestinationFolder' } as const

export function placeToRemember(
    items: SelectItem[],
    shown: string | null,
    host: Host = currentHost()
): string | undefined {
    const first = items[0]
    if (!first) return undefined
    if (shown) return shown
    const { remote, dir } = parentListingOf(first.path, host)
    return panelFolder(remote, dir) ?? undefined
}

/** remotes are the open config's remotes, or undefined while they aren't known. */
export function rememberedStart(
    place: string,
    allowedKeys: AllowedKey[] | undefined,
    host: Host = currentHost(),
    remotes?: readonly string[]
): string | undefined {
    if (!place || unknownRemote(place, remotes, host)) return undefined
    if (!allowedKeys) return place
    const needs = parsePath(place, host).kind === 'remote' ? 'REMOTES' : 'LOCAL_FS'
    return allowedKeys.includes(needs) ? place : undefined
}

export function usePickerMemory(
    kind: PlaceKind | undefined,
    allowedKeys: AllowedKey[] | undefined
): { start: string | undefined; remember: (items: SelectItem[], shown: string | null) => void } {
    const [place, setPlace] = usePref(PREF[kind ?? 'source'])
    const { remotes, query } = useRemotes()
    const names = query.isSuccess ? remotes.map((r) => r.name) : undefined
    const start = kind ? rememberedStart(place, allowedKeys, undefined, names) : undefined
    const remember = useCallback(
        (items: SelectItem[], shown: string | null) => {
            if (!kind) return
            const next = placeToRemember(items, shown)
            if (!next || next === place) return
            setPlace(next).catch((error: unknown) =>
                console.warn('could not remember the folder of the pick', error)
            )
        },
        [kind, place, setPlace]
    )
    return { start, remember }
}
