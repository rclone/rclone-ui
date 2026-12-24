export type ReadRange = (start: number, end: number) => Promise<Uint8Array<ArrayBuffer>>

export type ZipItem = {
    path: string
    isDir: boolean
    size: number
    packedSize: number
    method: number
    offset: number
}

const END = 0x06054b50
const END64 = 0x06064b50
const LOCATOR64 = 0x07064b50
const CENTRAL = 0x02014b50
const LOCAL = 0x04034b50
const ZIP64_EXTRA = 0x0001
const UTF8_NAME = 0x0800
const MAX32 = 0xffffffff
// The end record is 22 bytes and can carry a comment of up to 64 KB.
const TAIL = 22 + 0xffff
// Room for the extra field in an entry's local header, which can differ from the central one.
const LOCAL_EXTRA = 1024
// Bytes 0x80 to 0xFF of code page 437, which a name uses when it is not UTF-8.
const CP437 =
    'ÇüéâäàåçêëèïîìÄÅÉæÆôöòûùÿÖÜ¢£¥₧ƒáíóúñÑªº¿⌐¬½¼¡«»░▒▓│┤╡╢╖╕╣║╗╝╜╛┐└┴┬├─┼╞╟╚╔╩╦╠═╬╧╨╤╥╙╘╒╓╫╪┘┌█▄▌▐▀αßΓπΣσµτΦΘΩδ∞φε∩≡±≥≤⌠⌡÷≈°∙·√ⁿ²■\u00a0'

const utf8 = new TextDecoder()
const strictUtf8 = new TextDecoder('utf-8', { fatal: true })

function view(bytes: Uint8Array): DataView {
    return new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength)
}

function decodeName(raw: Uint8Array, flags: number): string {
    if (flags & UTF8_NAME) return utf8.decode(raw)
    // Many tools write UTF-8 names without the flag.
    try {
        return strictUtf8.decode(raw)
    } catch {
        const chars = Array.from(raw, (b) => (b < 0x80 ? String.fromCharCode(b) : CP437[b - 0x80]))
        return chars.join('')
    }
}

/** Reads parts of the file at `url` with HTTP range requests. */
export function rangeReader(url: string, signal?: AbortSignal): ReadRange {
    return async (start, end) => {
        const res = await fetch(url, { headers: { Range: `bytes=${start}-${end - 1}` }, signal })
        if (!res.ok) throw new Error(`HTTP ${res.status}`)
        const bytes = new Uint8Array(await res.arrayBuffer())
        return res.status === 206 ? bytes : bytes.subarray(start, end)
    }
}

async function inflate(data: Uint8Array<ArrayBuffer>): Promise<Uint8Array<ArrayBuffer>> {
    const stream = new Blob([data]).stream().pipeThrough(new DecompressionStream('deflate-raw'))
    return new Uint8Array(await new Response(stream).arrayBuffer())
}

async function openZip(
    read: ReadRange,
    size: number
): Promise<{ items: ZipItem[]; bytes: ReadRange } | null> {
    const tailStart = Math.max(0, size - TAIL)
    const tail = await read(tailStart, size)
    const bytes: ReadRange = (start, end) =>
        start >= tailStart
            ? Promise.resolve(tail.subarray(start - tailStart, end - tailStart))
            : read(start, end)

    const t = view(tail)
    let end = tail.length - 22
    while (end >= 0 && t.getUint32(end, true) !== END) end--
    if (end < 0) return null
    let count = t.getUint16(end + 10, true)
    let directoryLength = t.getUint32(end + 12, true)
    let directoryStart = t.getUint32(end + 16, true)
    // A file over 4 GB or with over 65,535 entries keeps the real values in a ZIP64 record.
    if (end >= 20 && t.getUint32(end - 20, true) === LOCATOR64) {
        const at = Number(t.getBigUint64(end - 12, true))
        if (at + 56 > size) return null
        const record = view(await bytes(at, at + 56))
        if (record.getUint32(0, true) !== END64) return null
        count = Number(record.getBigUint64(32, true))
        directoryLength = Number(record.getBigUint64(40, true))
        directoryStart = Number(record.getBigUint64(48, true))
    }
    if (directoryStart + directoryLength > size) return null
    const directory = await bytes(directoryStart, directoryStart + directoryLength)

    const d = view(directory)
    const items: ZipItem[] = []
    for (let p = 0, i = 0; i < count && p + 46 <= directory.length; i++) {
        if (d.getUint32(p, true) !== CENTRAL) return null
        const nameEnd = p + 46 + d.getUint16(p + 28, true)
        const extraEnd = Math.min(directory.length, nameEnd + d.getUint16(p + 30, true))
        const path = decodeName(directory.subarray(p + 46, nameEnd), d.getUint16(p + 8, true))
        let packedSize = d.getUint32(p + 20, true)
        let unpackedSize = d.getUint32(p + 24, true)
        let offset = d.getUint32(p + 42, true)
        for (let e = nameEnd; e + 4 <= extraEnd; e += 4 + d.getUint16(e + 2, true)) {
            if (d.getUint16(e, true) !== ZIP64_EXTRA) continue
            // The 64-bit values are there only for the fields that are full, in this order.
            let at = e + 4
            if (unpackedSize === MAX32) {
                unpackedSize = Number(d.getBigUint64(at, true))
                at += 8
            }
            if (packedSize === MAX32) {
                packedSize = Number(d.getBigUint64(at, true))
                at += 8
            }
            if (offset === MAX32) offset = Number(d.getBigUint64(at, true))
        }
        items.push({
            path,
            isDir: path.endsWith('/'),
            size: unpackedSize,
            packedSize,
            method: d.getUint16(p + 10, true),
            offset,
        })
        p = extraEnd + d.getUint16(p + 32, true)
    }
    return { items, bytes }
}

/**
 * Lists the entries of a ZIP file. It reads only the end of the file, where the list is, so a
 * large file costs no more than a small one. Returns null if the file is not a ZIP.
 */
export async function readZipDirectory(read: ReadRange, size: number): Promise<ZipItem[] | null> {
    return (await openZip(read, size))?.items ?? null
}

/**
 * Reads the first of `names` that a ZIP file holds. It reads only the end of the file and that
 * entry. Returns null if the file is not a ZIP or holds none of the names.
 */
export async function readZipEntry(
    read: ReadRange,
    size: number,
    names: readonly string[]
): Promise<{ name: string; data: Uint8Array<ArrayBuffer> } | null> {
    const zip = await openZip(read, size)
    if (!zip) return null
    const byPath = new Map(zip.items.map((item) => [item.path, item]))
    const name = names.find((n) => byPath.has(n))
    const entry = name === undefined ? undefined : byPath.get(name)
    if (name === undefined || entry === undefined) return null

    const room = 30 + name.length + LOCAL_EXTRA + entry.packedSize
    const chunk = await zip.bytes(entry.offset, Math.min(size, entry.offset + room))
    const l = view(chunk)
    if (l.getUint32(0, true) !== LOCAL) return null
    const start = 30 + l.getUint16(26, true) + l.getUint16(28, true)
    const data =
        start + entry.packedSize <= chunk.length
            ? chunk.subarray(start, start + entry.packedSize)
            : await zip.bytes(entry.offset + start, entry.offset + start + entry.packedSize)

    if (entry.method === 0) return { name, data }
    if (entry.method === 8) return { name, data: await inflate(data) }
    return null
}
