export const SNIFF_BYTES = 4096

// '?' matches any byte.
const SIGNATURES: [string, string][] = [
    ['%PDF-', 'pdf'],
    ['{\\rtf', 'rtf'],
    ['PK\x03\x04', 'zip'],
    ['\x89PNG\r\n\x1a\n', 'png'],
    ['\xff\xd8\xff', 'jpg'],
    ['GIF8?a', 'gif'],
    ['RIFF????WEBP', 'webp'],
    ['BM????\0\0\0\0', 'bmp'],
    ['II*\0', 'tiff'],
    ['MM\0*', 'tiff'],
    ['ID3?\0', 'mp3'],
    ['fLaC', 'flac'],
    ['OggS\0', 'ogg'],
    ['RIFF????WAVE', 'wav'],
]

const BRANDS = new Map([
    ['heic', 'heic'],
    ['heix', 'heic'],
    ['heim', 'heic'],
    ['heis', 'heic'],
    ['hevc', 'heic'],
    ['hevx', 'heic'],
    ['mif1', 'heif'],
    ['msf1', 'heif'],
    ['avif', 'avif'],
    ['avis', 'avif'],
    ['qt  ', 'mov'],
    ['M4A ', 'm4a'],
    ['M4B ', 'm4a'],
])

function matches(head: Uint8Array, magic: string, at = 0): boolean {
    if (head.length < at + magic.length) return false
    for (let i = 0; i < magic.length; i++) {
        if (magic[i] !== '?' && head[at + i] !== magic.charCodeAt(i)) return false
    }
    return true
}

function latin1(head: Uint8Array, start: number, end: number): string {
    return String.fromCharCode(...head.subarray(start, end))
}

function isText(head: Uint8Array): boolean {
    if (head.includes(0)) return false
    try {
        // stream: the head can end inside a character.
        new TextDecoder('utf-8', { fatal: true }).decode(head, { stream: true })
        return true
    } catch {
        return false
    }
}

/** The extension of the format that a file's first bytes show, or null if no preview knows it. */
export function sniff(head: Uint8Array): string | null {
    const signature = SIGNATURES.find(([magic]) => matches(head, magic))
    if (signature) return signature[1]
    if (matches(head, 'ftyp', 4)) {
        const brand = latin1(head, 8, 12)
        return BRANDS.get(brand) ?? (brand.startsWith('3g') ? '3gp' : 'mp4')
    }
    if (matches(head, '\x1a\x45\xdf\xa3')) {
        return latin1(head, 0, 64).includes('webm') ? 'webm' : 'mkv'
    }
    return isText(head) ? 'txt' : null
}
