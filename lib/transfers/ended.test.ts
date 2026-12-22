import { describe, expect, it, test, vi } from 'vitest'
import searchCases from '../../testdata/transfer_search_cases.json'
import type { Transfers } from '../core/types'
import {
    CLEARED,
    DELETED,
    ENDED_CAP,
    ENDED_PAGE,
    type EndedAsk,
    EndedList,
    endedChange,
    isDeletion,
    latestEnd,
    matches,
    mergeRows,
} from './ended'

const row = (n: number, endedAt = 1000 + n, extra: Partial<Transfers.Transfer> = {}) =>
    ({
        id: `${n}-x`,
        seq: n,
        createdAt: n,
        startedAt: n,
        endedAt,
        state: 'completed',
        operation: 'copy',
        sources: ['/a'],
        destination: 'gdrive:b',
        isDryRun: false,
        origin: { kind: 'page' },
        error: '',
        stats: null,
        live: null,
        ...extra,
    }) as Transfers.Transfer

const flush = () => new Promise((resolve) => setTimeout(resolve, 0))

function core(rows: Transfers.Transfer[]) {
    const asked: EndedAsk[] = []
    const fetch = async (ask: EndedAsk) => {
        asked.push(ask)
        let found = [...rows].sort((a, b) => b.createdAt - a.createdAt)
        if (ask.state) found = found.filter((t) => t.state === ask.state)
        found = found.filter((t) => matches(t, ask.search))
        if (ask.after) {
            found = found
                .filter((t) => (t.endedAt ?? 0) >= ask.after)
                .sort((a, b) => (a.endedAt ?? 0) - (b.endedAt ?? 0))
        } else if (ask.before) {
            // Like the core, which no longer knows where a deleted row was.
            const at = found.findIndex((t) => t.id === ask.before)
            if (at === -1) return { items: [], more: false }
            found = found.slice(at + 1)
        }
        const page = found.slice(0, ask.limit)
        return { items: page, more: found.length > ask.limit }
    }
    return { asked, fetch }
}

describe('matches', () => {
    const { transfer, searches } = searchCases as {
        transfer: Partial<Transfers.Transfer>
        searches: { search: string; matches: boolean }[]
    }
    const t = row(transfer.seq ?? 0, 0, transfer)
    it.each(searches)('$search: $matches', ({ search, matches: want }) => {
        expect(matches(t, search)).toBe(want)
    })
})

describe('mergeRows', () => {
    it('keeps each transfer once, newest first, and cuts at the cap', () => {
        const held = [row(3), row(2), row(1)]
        const { items, cut } = mergeRows(
            held,
            [row(2, 5, { state: 'failed' as Transfers.State }), row(4)],
            3
        )
        expect(items.map((t) => t.seq)).toEqual([4, 3, 2])
        expect(items[2].state).toBe('failed')
        expect(cut).toBe(true)
    })
})

describe('latestEnd', () => {
    it('is the latest end, not the newest row', () => {
        expect(latestEnd([row(3, 10), row(2, 50), row(1, 20)])).toBe(50)
        expect(latestEnd([])).toBe(0)
    })
})

describe('endedChange', () => {
    it('asks for the newer rows when a transfer ends, and for all of them after a clear', () => {
        expect(CLEARED).toBe('cleared')
        expect(DELETED).toBe('deleted')
        for (const state of ['queued', 'running', 'dropped']) {
            expect(endedChange(state)).toBe('none')
            expect(isDeletion(state)).toBe(false)
        }
        for (const state of ['completed', 'failed', 'stopped', 'interrupted']) {
            expect(endedChange(state)).toBe('newer')
            expect(isDeletion(state)).toBe(false)
        }
        expect(endedChange(DELETED)).toBe('drop')
        expect(endedChange(CLEARED)).toBe('all')
        expect(isDeletion(DELETED)).toBe(true)
        expect(isDeletion(CLEARED)).toBe(true)
    })
})

describe('EndedList', () => {
    it('loads pages of 200 and holds at most 5,000 rows', async () => {
        expect(ENDED_PAGE).toBe(200)
        expect(ENDED_CAP).toBe(5000)
        const rows = Array.from({ length: 5300 }, (_, i) => row(i + 1))
        const { fetch, asked } = core(rows)
        const list = new EndedList(fetch)
        list.setFilter({ state: '', search: '' })
        await flush()
        expect(list.snapshot().items).toHaveLength(200)
        expect(asked[0]).toMatchObject({ limit: 200, before: '', after: 0 })
        for (let i = 0; i < 40; i++) {
            list.older()
            await flush()
        }
        const state = list.snapshot()
        expect(state.items).toHaveLength(5000)
        expect(state.hasOlder).toBe(false)
        expect(asked.length).toBe(25)
        expect(asked[1].before).toBe(rows[5299 - 199].id)
    })

    it('asks only for the rows that ended since, and keeps the filter', async () => {
        const rows = [row(1), row(2), row(3, 1003, { state: 'failed' as Transfers.State })]
        const { fetch, asked } = core(rows)
        const list = new EndedList(fetch)
        list.setFilter({ state: 'completed', search: '' })
        await flush()
        expect(list.snapshot().items.map((t) => t.seq)).toEqual([2, 1])
        rows.push(row(4), row(5, 1005, { state: 'failed' as Transfers.State }))
        list.newer()
        await flush()
        expect(asked[1]).toMatchObject({ state: 'completed', after: 1002 })
        expect(list.snapshot().items.map((t) => t.seq)).toEqual([4, 2, 1])
    })

    it('follows a newer page that stopped at its limit with the next one', async () => {
        const rows = [row(1)]
        const { fetch, asked } = core(rows)
        const list = new EndedList(fetch, 100, 2)
        list.setFilter({ state: '', search: '' })
        await flush()
        rows.push(row(2), row(3), row(4), row(5))
        list.newer()
        for (let i = 0; i < 5; i++) await flush()
        expect(list.snapshot().items.map((t) => t.seq)).toEqual([5, 4, 3, 2, 1])
        expect(asked.map((a) => a.after)).toEqual([0, 1001, 1002, 1003, 1004])
        expect(list.snapshot().loading).toBe(false)
    })

    it('stops following when the ends stay in the same millisecond', async () => {
        const rows = [row(1)]
        const { fetch, asked } = core(rows)
        const list = new EndedList(fetch, 100, 2)
        list.setFilter({ state: '', search: '' })
        await flush()
        rows.push(row(2, 1001), row(3, 1001), row(4, 1001))
        list.newer()
        for (let i = 0; i < 5; i++) await flush()
        expect(asked.length).toBe(2)
        expect(list.snapshot().loading).toBe(false)
    })

    it('asks for a newer page again when one is asked for while another is on its way', async () => {
        const rows = [row(1)]
        const { fetch, asked } = core(rows)
        const list = new EndedList(fetch)
        list.setFilter({ state: '', search: '' })
        list.newer()
        list.newer()
        await flush()
        await flush()
        expect(asked.map((a) => a.after)).toEqual([0, 1001])
    })

    it('drops the answer for a filter that changed', async () => {
        const rows = [row(1, 1001, { destination: 'gdrive:photos' }), row(2)]
        const { fetch } = core(rows)
        const list = new EndedList(fetch)
        list.setFilter({ state: '', search: '' })
        list.setFilter({ state: '', search: 'photos' })
        await flush()
        expect(list.snapshot().items.map((t) => t.seq)).toEqual([1])
    })

    it('keeps its rows while a refresh is on its way, then shows only the newest page', async () => {
        const rows = Array.from({ length: 450 }, (_, i) => row(i + 1))
        const { fetch } = core(rows)
        const list = new EndedList(fetch)
        list.setFilter({ state: '', search: '' })
        await flush()
        list.older()
        await flush()
        expect(list.snapshot().items).toHaveLength(400)
        list.refresh()
        expect(list.snapshot().items).toHaveLength(400)
        await flush()
        expect(list.snapshot().items).toHaveLength(200)
        expect(list.snapshot().hasOlder).toBe(true)
    })

    it('drops every row after a clear when it shows the first page again', async () => {
        const rows = Array.from({ length: 450 }, (_, i) => row(i + 1))
        const { fetch } = core(rows)
        const list = new EndedList(fetch)
        list.setFilter({ state: '', search: '' })
        await flush()
        list.older()
        await flush()
        expect(list.snapshot().items).toHaveLength(400)
        rows.length = 0
        list.newer()
        await flush()
        expect(list.snapshot().items).toHaveLength(400)
        await list.refresh()
        expect(list.snapshot()).toMatchObject({ items: [], hasOlder: false, error: null })
    })

    it('asks once for a clear that the window and transfers.changed both show', async () => {
        const rows = [row(1), row(2)]
        const { asked, fetch } = core(rows)
        const list = new EndedList(fetch)
        list.setFilter({ state: '', search: '' })
        await flush()
        rows.length = 0
        const before = asked.length
        const fromWindow = list.afterClear()
        const fromChange = list.afterClear()
        expect(fromChange).toBe(fromWindow)
        await fromChange
        expect(asked).toHaveLength(before + 1)
        expect(list.snapshot()).toMatchObject({ items: [], loading: false, error: null })

        // A clear after that page came is another clear: it asks again.
        await list.afterClear()
        expect(asked).toHaveLength(before + 2)
    })

    it('lets a clear wait for the rows that the first clear asked for', async () => {
        const pages: ((page: { items: Transfers.Transfer[]; more: boolean }) => void)[] = []
        const list = new EndedList(() => new Promise((resolve) => pages.push(resolve)))
        list.setFilter({ state: '', search: '' })
        pages[0]({ items: [row(1), row(2)], more: false })
        await flush()
        let shown = false
        const fromChange = list.afterClear()
        list.afterClear().then(() => {
            shown = true
        })
        await flush()
        expect(pages).toHaveLength(2)
        expect(shown).toBe(false)
        pages[1]({ items: [], more: false })
        await fromChange
        await flush()
        expect(shown).toBe(true)
        expect(list.snapshot().items).toEqual([])
    })

    it('never joins a clear to a plain refresh or a new filter, which may be older', async () => {
        const rows = [row(1)]
        const { asked, fetch } = core(rows)
        const list = new EndedList(fetch)
        list.setFilter({ state: '', search: '' })
        await flush()
        const before = asked.length

        list.refresh()
        list.afterClear()
        expect(asked).toHaveLength(before + 2)
        await flush()

        list.afterClear()
        list.refresh()
        list.afterClear()
        expect(asked).toHaveLength(before + 5)
        await flush()

        list.afterClear()
        list.setFilter({ state: 'failed', search: '' })
        list.afterClear()
        expect(asked).toHaveLength(before + 8)
        await flush()
        expect(list.snapshot()).toMatchObject({ items: [], loading: false })
    })

    it('reports a failure, and retries what failed', async () => {
        let fail = true
        const list = new EndedList(async () => {
            if (fail) throw new Error('core down')
            return { items: [row(1)], more: false }
        })
        list.setFilter({ state: '', search: '' })
        await flush()
        expect(list.snapshot()).toMatchObject({ settled: true, loading: false })
        expect(String(list.snapshot().error)).toContain('core down')
        fail = false
        list.retry()
        await flush()
        expect(list.snapshot()).toMatchObject({ error: null, items: [row(1)] })
    })
})

test('a transfer is found by its operation as History names it', () => {
    const transfer = {
        ...searchCases.transfer,
        operation: 'delete-folder',
    } as unknown as Transfers.Transfer
    expect(matches(transfer, 'eliminar carpeta', 'Eliminar carpeta')).toBe(true)
    expect(matches(transfer, 'delete-folder', 'Eliminar carpeta')).toBe(true)
    expect(matches(transfer, 'eliminar carpeta')).toBe(false)
})

describe('EndedList cursor and question time', () => {
    it('starts an older page after the last page, when a late row is at the end', async () => {
        const rows = Array.from({ length: 300 }, (_, i) => row(i + 1))
        const { fetch, asked } = core(rows)
        const list = new EndedList(fetch)
        list.setFilter({ state: '', search: '' })
        await flush()
        rows.push(row(0, 5000))
        list.newer()
        await flush()
        expect(list.snapshot().items.at(-1)?.seq).toBe(0)
        list.older()
        await flush()
        expect(asked.at(-1)?.before).toBe(row(101).id)
        expect(
            list
                .snapshot()
                .items.map((t) => t.seq)
                .sort((a, b) => a - b)
        ).toEqual(Array.from({ length: 301 }, (_, i) => i))
    })

    it('records when it asked, not when the answer arrived', async () => {
        let answer: (page: { items: Transfers.Transfer[]; more: boolean }) => void = () => {}
        const list = new EndedList(() => new Promise((resolve) => (answer = resolve)))
        const now = vi.spyOn(Date, 'now').mockReturnValue(1000)
        try {
            list.setFilter({ state: '', search: '' })
            now.mockReturnValue(5000)
            answer({ items: [row(1)], more: false })
            await flush()
            expect(list.snapshot().askedAt).toBe(1000)
        } finally {
            now.mockRestore()
        }
    })
})

describe('EndedList drop', () => {
    const seqs = (list: EndedList) => list.snapshot().items.map((t) => t.seq)
    const forget = (rows: Transfers.Transfer[], seq: number) => {
        rows.splice(
            rows.findIndex((t) => t.seq === seq),
            1
        )
        return row(seq).id
    }

    it('takes the row away without asking for the rows again', async () => {
        const rows = [row(1), row(2), row(3)]
        const { fetch, asked } = core(rows)
        const list = new EndedList(fetch)
        list.setFilter({ state: '', search: '' })
        await flush()
        list.drop(forget(rows, 2))
        expect(seqs(list)).toEqual([3, 1])
        const shown = list.snapshot()
        list.drop('not-shown')
        list.drop(row(2).id)
        expect(list.snapshot()).toBe(shown)
        await flush()
        expect(asked).toHaveLength(1)
    })

    it('goes on with the older rows from the row above the deleted one they started from', async () => {
        const rows = Array.from({ length: 300 }, (_, i) => row(i + 1))
        const { fetch, asked } = core(rows)
        const list = new EndedList(fetch)
        list.setFilter({ state: '', search: '' })
        await flush()
        expect(list.snapshot().items.at(-1)?.seq).toBe(101)
        list.drop(forget(rows, 101))
        list.older()
        await flush()
        expect(asked.at(-1)?.before).toBe(row(102).id)
        expect(seqs(list)).toEqual(
            Array.from({ length: 300 }, (_, i) => 300 - i).filter((n) => n !== 101)
        )
        expect(list.snapshot().hasOlder).toBe(false)
    })

    it('starts again from the top when the only row was the one deleted', async () => {
        const rows = [row(1), row(2), row(3)]
        const { fetch, asked } = core(rows)
        const list = new EndedList(fetch, 100, 1)
        list.setFilter({ state: '', search: '' })
        await flush()
        expect(seqs(list)).toEqual([3])
        list.drop(forget(rows, 3))
        expect(seqs(list)).toEqual([])
        expect(list.snapshot().hasOlder).toBe(true)
        list.older()
        await flush()
        expect(asked.at(-1)?.before).toBe('')
        expect(seqs(list)).toEqual([2])
    })

    it('asks again for an older page that was on its way from the row deleted', async () => {
        const rows = Array.from({ length: 300 }, (_, i) => row(i + 1))
        const { fetch } = core(rows)
        const asked: string[] = []
        const answers: (() => void)[] = []
        const list = new EndedList((ask) => {
            if (!ask.before) return fetch(ask)
            asked.push(ask.before)
            // The core reads the rows when it answers: after the delete, for the first one.
            return new Promise((resolve) => answers.push(() => resolve(fetch(ask))))
        })
        list.setFilter({ state: '', search: '' })
        await flush()
        list.older()
        await flush()
        list.drop(forget(rows, 101))
        for (const answer of answers) answer()
        await flush()
        await flush()
        expect(asked).toEqual([row(101).id, row(102).id])
        expect(list.snapshot()).toMatchObject({ hasOlder: false, loading: false, error: null })
        expect(list.snapshot().items).toHaveLength(299)
    })

    it('leaves the deleted row out of a page asked for before the delete', async () => {
        const rows = [row(1), row(2)]
        const { fetch } = core(rows)
        let answer = () => {}
        const list = new EndedList(async (ask) => {
            const page = await fetch(ask)
            if (!ask.after) return page
            return new Promise((resolve) => (answer = () => resolve(page)))
        })
        list.setFilter({ state: '', search: '' })
        await flush()
        rows.push(row(3))
        list.newer()
        await flush()
        list.drop(forget(rows, 3))
        answer()
        await flush()
        expect(seqs(list)).toEqual([2, 1])
    })
})
