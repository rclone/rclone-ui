/**
 * The tracked transfers that the record no longer has, so that nothing waits for them: a clear of
 * History, or a delete there, can take them while Commander is open. answer is the core's answer
 * for exactly ids, or undefined while it is on its way, which changes nothing. Returns held itself
 * when nothing new is gone.
 */
export function goneOf(
    held: ReadonlySet<string>,
    ids: readonly string[],
    answer: readonly { transfer: { id: string } }[] | undefined
): ReadonlySet<string> {
    if (answer === undefined) return held
    const known = new Set(answer.map((item) => item.transfer.id))
    const lost = ids.filter((id) => !known.has(id) && !held.has(id))
    return lost.length === 0 ? held : new Set([...held, ...lost])
}
