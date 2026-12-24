// Destinations that hold no text of the document's body.
const SKIPPED = new Set([
    'fonttbl',
    'colortbl',
    'stylesheet',
    'info',
    'pict',
    'object',
    'fldinst',
    'header',
    'headerl',
    'headerr',
    'headerf',
    'footer',
    'footerl',
    'footerr',
    'footerf',
    'footnote',
    'shppict',
    'nonshppict',
    'sp',
    'listtable',
    'listoverridetable',
    'list',
    'listoverride',
])

const WORDS = new Map([
    ['par', '\n'],
    ['line', '\n'],
    ['sect', '\n'],
    ['page', '\n'],
    ['row', '\n'],
    ['nestrow', '\n'],
    ['tab', '\t'],
    ['cell', '\t'],
    ['nestcell', '\t'],
    ['emdash', '\u2014'],
    ['endash', '\u2013'],
    ['bullet', '\u2022'],
    ['lquote', '\u2018'],
    ['rquote', '\u2019'],
    ['ldblquote', '\u201c'],
    ['rdblquote', '\u201d'],
    ['emspace', '\u2003'],
    ['enspace', '\u2002'],
    ['qmspace', '\u2005'],
])

const SYMBOLS = new Map([
    ['\\', '\\'],
    ['{', '{'],
    ['}', '}'],
    ['~', '\u00a0'],
    ['_', '\u2011'],
    ['-', ''],
    ['\n', '\n'],
    ['\r', '\n'],
])

const ENCODINGS = new Map([
    [932, 'shift_jis'],
    [936, 'gbk'],
    [949, 'euc-kr'],
    [950, 'big5'],
    [10000, 'macintosh'],
])

// The code page of each font character set (\fcharset) that isn't the document's own.
const CHARSETS = new Map([
    [77, 10000],
    [128, 932],
    [129, 949],
    [134, 936],
    [136, 950],
    [161, 1253],
    [162, 1254],
    [163, 1258],
    [177, 1255],
    [178, 1256],
    [186, 1257],
    [204, 1251],
    [222, 874],
    [238, 1250],
])

const decoders = new Map<number, TextDecoder>()

function decoderFor(codePage: number): TextDecoder {
    let decoder = decoders.get(codePage)
    if (!decoder) {
        try {
            decoder = new TextDecoder(ENCODINGS.get(codePage) ?? `windows-${codePage}`)
        } catch {
            decoder = new TextDecoder('windows-1252')
        }
        decoders.set(codePage, decoder)
    }
    return decoder
}

const isLetter = (c: number) => (c >= 0x61 && c <= 0x7a) || (c >= 0x41 && c <= 0x5a)
const isDigit = (c: number) => c >= 0x30 && c <= 0x39
const ascii = (rtf: Uint8Array, start: number, end: number) =>
    String.fromCharCode(...rtf.subarray(start, end))

type Group = { skip: boolean; uc: number; font: number | null }

/** The text of an RTF document, without its formatting, pictures, headers or footnotes. */
export function rtfToText(rtf: Uint8Array): string {
    let codePage = 1252
    const fontCodePages = new Map<number, number>()
    let defaultFont: number | null = null
    let definedFont: number | null = null
    let group: Group = { skip: false, uc: 1, font: null }
    const groups: Group[] = []
    // A \* says to skip its group only when it opens the group.
    let opening = false
    const out: string[] = []
    let bytes: number[] = []
    // How many characters after a \u are its stand-in for readers without Unicode.
    let fallback = 0

    const flush = () => {
        if (bytes.length === 0) return
        const run = Uint8Array.from(bytes)
        bytes = []
        const font = group.font === null ? undefined : fontCodePages.get(group.font)
        let text = decoderFor(font ?? codePage).decode(run)
        // LibreOffice gives its symbol font a code page that can't decode the font's bytes.
        if (font !== undefined && text.includes('\ufffd')) text = decoderFor(codePage).decode(run)
        out.push(text)
    }
    const put = (text: string) => {
        if (group.skip) return
        flush()
        out.push(text)
    }
    const char = (byte: number | null, text = '') => {
        if (group.skip) return
        if (fallback > 0) {
            fallback--
            return
        }
        if (byte === null) put(text)
        else bytes.push(byte)
    }

    for (let i = 0; i < rtf.length; ) {
        const c = rtf[i]
        if (c === 0x7b) {
            flush()
            groups.push(group)
            group = { ...group }
            fallback = 0
            opening = true
            i++
            continue
        }
        if (c === 0x7d) {
            flush()
            const outer = groups.pop()
            if (!outer || groups.length === 0) break
            group = outer
            fallback = 0
            opening = false
            i++
            continue
        }
        if (c === 0x0d || c === 0x0a) {
            i++
            continue
        }
        const opened = opening
        opening = false
        if (c !== 0x5c) {
            char(c)
            i++
            continue
        }

        const next = rtf[i + 1]
        if (next === 0x27) {
            const byte = Number.parseInt(ascii(rtf, i + 2, i + 4), 16)
            if (!Number.isNaN(byte)) char(byte)
            i += 4
            continue
        }
        if (next === 0x2a) {
            if (opened) group.skip = true
            i += 2
            continue
        }
        if (!isLetter(next)) {
            const symbol = SYMBOLS.get(String.fromCharCode(next))
            if (symbol !== undefined) char(null, symbol)
            i += 2
            continue
        }

        let end = i + 1
        while (isLetter(rtf[end])) end++
        const word = ascii(rtf, i + 1, end)
        let after = end
        if (rtf[after] === 0x2d || isDigit(rtf[after])) after++
        while (isDigit(rtf[after])) after++
        const param = after > end ? Number(ascii(rtf, end, after)) : null
        if (rtf[after] === 0x20) after++
        i = after

        switch (word) {
            case 'u': {
                if (param !== null) {
                    const code = param < 0 ? param + 0x10000 : param
                    // Symbol fonts such as Wingdings use U+F020 to U+F0FF, which other fonts can't show.
                    // Most of these characters are list bullets.
                    put(code >= 0xf020 && code <= 0xf0ff ? '\u2022' : String.fromCharCode(code))
                }
                fallback = group.uc
                break
            }
            case 'uc':
                group.uc = param ?? 1
                break
            case 'ansicpg':
                flush()
                codePage = param ?? 1252
                break
            case 'mac':
                flush()
                codePage = 10000
                break
            case 'f':
                flush()
                group.font = param
                definedFont = param
                break
            case 'fcharset': {
                const fontCodePage = param === null ? undefined : CHARSETS.get(param)
                if (definedFont !== null && fontCodePage !== undefined) {
                    fontCodePages.set(definedFont, fontCodePage)
                }
                break
            }
            case 'deff':
                defaultFont = param
                group.font = param
                break
            case 'plain':
                flush()
                group.font = defaultFont
                break
            case 'bin':
                i += param ?? 0
                break
            default: {
                if (SKIPPED.has(word)) {
                    group.skip = true
                    break
                }
                const text = WORDS.get(word)
                if (text !== undefined) put(text)
            }
        }
    }
    flush()
    return out.join('')
}
