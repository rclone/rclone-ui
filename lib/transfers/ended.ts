import type { Transfers } from '../core/types'

type Transfer = Transfers.Transfer

export const ENDED_PAGE = 200
export const ENDED_CAP = 5000

export type EndedState = '' | 'completed' | 'failed' | 'stopped'

export interface EndedFilter {
    state: EndedState
    search: string
}

export interface EndedAsk extends EndedFilter {
    before: string
    after: number
    limit: number
}

export type EndedFetch = (ask: EndedAsk) => Promise<{ items: Transfer[]; more: boolean }>

export interface EndedSnapshot {
    items: Transfer[]
    hasOlder: boolean
    loading: boolean
    settled: boolean
    error: unknown
    olderFailed: boolean
    askedAt: number
}

/** transfers.changed reports this state, with no transfer, when the ended transfers were deleted. */
export const CLEARED = 'cleared'
/** transfers.changed reports this state, with the transfer, when one ended transfer was deleted. */
export const DELETED = 'deleted'

/** Whether a transfers.changed state says that a record was deleted, not that a transfer changed. */
export function isDeletion(state: string): boolean {
    return state === CLEARED || state === DELETED
}

/**
 * What a transfers.changed event asks of the ended list: nothing for a transfer that is still open
 * or was dropped, the newer rows for one that ended, the transfer's row gone for one that was
 * deleted, and all the rows again after a clear, which only a new first page drops.
 */
export function endedChange(state: string): 'none' | 'newer' | 'drop' | 'all' {
    if (state === CLEARED) return 'all'
    if (state === DELETED) return 'drop'
    return state === 'queued' || state === 'running' || state === 'dropped' ? 'none' : 'newer'
}

export const newestFirst = (a: Transfer, b: Transfer) =>
    b.createdAt - a.createdAt || (a.id < b.id ? 1 : a.id > b.id ? -1 : 0)

export function matches(
    transfer: Pick<Transfer, 'seq' | 'operation' | 'destination' | 'error' | 'sources' | 'origin'>,
    search: string,
    name = ''
): boolean {
    const needle = search.trim().toLowerCase()
    if (!needle) return true
    return [
        `#${transfer.seq}`,
        transfer.operation,
        name,
        transfer.destination ?? '',
        transfer.error ?? '',
        transfer.origin?.name ?? '',
        ...transfer.sources,
    ].some((text) => text.toLowerCase().includes(needle))
}

export function latestEnd(items: readonly Transfer[]): number {
    let latest = 0
    for (const item of items) if ((item.endedAt ?? 0) > latest) latest = item.endedAt ?? 0
    return latest
}

export function mergeRows(
    held: readonly Transfer[],
    fresh: readonly Transfer[],
    cap = ENDED_CAP
): { items: Transfer[]; cut: boolean } {
    const byId = new Map<string, Transfer>()
    for (const item of held) byId.set(item.id, item)
    for (const item of fresh) byId.set(item.id, item)
    const all = [...byId.values()].sort(newestFirst)
    return { items: all.slice(0, cap), cut: all.length > cap }
}

const INITIAL: EndedSnapshot = {
    items: [],
    hasOlder: false,
    loading: false,
    settled: false,
    error: null,
    olderFailed: false,
    askedAt: 0,
}

type Direction = 'first' | 'older' | 'newer'

export class EndedList {
    private state: EndedSnapshot = INITIAL
    private filter: EndedFilter = { state: '', search: '' }
    private readonly watchers = new Set<() => void>()
    private inFlight: Direction | null = null
    private queue: Direction[] = []
    private generation = 0
    private cursor = ''
    /** The transfers deleted since the first page was asked: a page asked before leaves them out. */
    private readonly gone = new Set<string>()
    /** The first page that afterClear asked for, while it is on its way. */
    private clearing: Promise<void> | null = null

    constructor(
        private readonly fetch: EndedFetch,
        private readonly cap = ENDED_CAP,
        private readonly limit = ENDED_PAGE
    ) {}

    subscribe = (watcher: () => void) => {
        this.watchers.add(watcher)
        return () => {
            this.watchers.delete(watcher)
        }
    }

    snapshot = () => this.state

    setFilter(filter: EndedFilter) {
        this.filter = filter
        this.first()
    }

    first = () => {
        this.generation += 1
        this.inFlight = null
        this.queue = []
        this.gone.clear()
        this.clearing = null
        this.set({ ...INITIAL, askedAt: this.state.askedAt })
        this.request('first')
    }

    refresh = () => {
        this.generation += 1
        this.inFlight = null
        this.queue = []
        this.gone.clear()
        this.clearing = null
        return this.request('first')
    }

    /**
     * Shows the first page again after the ended transfers were cleared. The window that clears
     * asks for it, and so does transfers.changed, in either order: both are asked once the
     * delete is written, so the second waits for the page the first asked for instead of asking
     * again. A plain refresh may have been asked before the delete, so it is never joined.
     */
    afterClear = () => {
        if (this.clearing) return this.clearing
        const done = this.refresh().finally(() => {
            if (this.clearing === done) this.clearing = null
        })
        this.clearing = done
        return done
    }

    /**
     * Takes away the row of a transfer whose record was deleted, without asking for the rows
     * again. The older rows go on from the row above it when it was the one they started from:
     * the core no longer knows where it was.
     */
    drop = (id: string) => {
        this.gone.add(id)
        const { items } = this.state
        const at = items.findIndex((item) => item.id === id)
        if (id === this.cursor) {
            this.cursor = at === -1 ? (items.at(-1)?.id ?? '') : (items[at - 1]?.id ?? '')
            if (this.inFlight === 'older') {
                this.generation += 1
                this.inFlight = null
                this.request('older')
            }
        }
        if (at !== -1) this.set({ items: items.filter((item) => item.id !== id) })
    }

    older = () => {
        if (!this.state.hasOlder || this.inFlight === 'older') return
        this.want('older')
    }

    newer = () => this.want(this.state.items.length === 0 ? 'first' : 'newer')

    retry = () => (this.state.olderFailed ? this.older() : this.first())

    private want(direction: Direction) {
        if (this.inFlight !== null) {
            if (!this.queue.includes(direction)) this.queue.push(direction)
            return
        }
        this.request(direction)
    }

    private set(next: Partial<EndedSnapshot>) {
        this.state = { ...this.state, ...next }
        for (const watcher of this.watchers) watcher()
    }

    private async request(direction: Direction) {
        const generation = this.generation
        const { items } = this.state
        const ask: EndedAsk = {
            ...this.filter,
            before: direction === 'older' ? this.cursor : '',
            after: direction === 'newer' ? latestEnd(items) : 0,
            limit: this.limit,
        }
        this.inFlight = direction
        const askedAt = Date.now()
        this.set({ loading: true })
        let more = false
        try {
            const page = await this.fetch(ask)
            if (generation !== this.generation) return
            this.take(direction, page.items, page.more, askedAt)
            more = page.more && latestEnd(this.state.items) > ask.after
        } catch (error) {
            if (generation !== this.generation) return
            this.set({ error, olderFailed: direction === 'older', settled: true })
        } finally {
            if (generation === this.generation) {
                this.inFlight = null
                if (direction === 'newer' && more && !this.queue.includes('newer')) {
                    this.queue.push('newer')
                }
                const next = this.queue.shift()
                if (next === 'older') this.older()
                else if (next) this.newer()
                if (this.inFlight === null) this.set({ loading: false })
            }
        }
    }

    private take(direction: Direction, page: Transfer[], more: boolean, askedAt: number) {
        const held = this.state
        const fresh = this.gone.size > 0 ? page.filter((item) => !this.gone.has(item.id)) : page
        const answered = { error: null, olderFailed: false, settled: true, askedAt }
        if (direction === 'first') {
            const items = fresh.slice(0, this.cap)
            this.cursor = items.at(-1)?.id ?? ''
            this.set({ ...answered, items, hasOlder: more || fresh.length > this.cap })
            return
        }
        const { items, cut } = mergeRows(held.items, fresh, this.cap)
        if (direction === 'older') {
            this.cursor = fresh.at(-1)?.id ?? this.cursor
            this.set({ ...answered, items, hasOlder: more && !cut && items.length < this.cap })
            return
        }
        this.set({ ...answered, items, hasOlder: held.hasOlder || cut })
    }
}
