import { beforeEach, expect, test, vi } from 'vitest'
import { coreFailure } from '../errors.testing'
import { deleteTransfer, onDeletedHere } from './index'

const fake = vi.hoisted(() => ({
    steps: [] as string[],
    deleteEnded: vi.fn(async (_id: string) => undefined as void),
}))

vi.mock('../core/api', () => ({ transfers: { DeleteEnded: fake.deleteEnded } }))

beforeEach(() => {
    fake.steps = []
    fake.deleteEnded.mockReset()
    fake.deleteEnded.mockImplementation(async (id: string) => {
        fake.steps.push(`core ${id}`)
    })
})

test('the lists of this window drop a deleted transfer once the core deleted it', async () => {
    const offA = onDeletedHere((id) => fake.steps.push(`a ${id}`))
    const offB = onDeletedHere((id) => fake.steps.push(`b ${id}`))
    await deleteTransfer('t1')
    expect(fake.steps).toEqual(['core t1', 'a t1', 'b t1'])
    offA()
    fake.steps = []
    await deleteTransfer('t2')
    expect(fake.steps).toEqual(['core t2', 'b t2'])
    offB()
})

test('a transfer the core did not delete stays in the lists', async () => {
    const dropped: string[] = []
    const off = onDeletedHere((id) => dropped.push(id))
    const failure = coreFailure('precondition', 'Only a transfer that has ended can be deleted')
    fake.deleteEnded.mockRejectedValueOnce(failure)
    await expect(deleteTransfer('t3')).rejects.toBe(failure)
    expect(dropped).toEqual([])
    off()
})

test('a transfer that another window deleted first is gone all the same', async () => {
    const dropped: string[] = []
    const off = onDeletedHere((id) => dropped.push(id))
    fake.deleteEnded.mockRejectedValueOnce(coreFailure('not_found', 'No such transfer'))
    await expect(deleteTransfer('t4')).resolves.toBeUndefined()
    expect(dropped).toEqual(['t4'])
    off()
})
