import { i18n, type Messages } from '@lingui/core'
import names from '../locales/languages.json'

export const ENGLISH = 'en'

export const PSEUDO = 'pseudo'

/** The languages that are written from right to left. */
const RTL: ReadonlySet<string> = new Set(['ar', 'fa', 'he', 'ur'])

export const LANGUAGES: Readonly<Record<string, string>> = names

const catalogs = import.meta.glob<{ messages: Messages }>('../locales/*/app.po')

const STORAGE_KEY = 'language'

/** The language that a setting gives: itself when the app has it, the system's when empty. */
export function languageOf(setting: string | undefined, system: string): string {
    if (!setting) return system
    return setting === PSEUDO || Object.hasOwn(LANGUAGES, setting) ? setting : ENGLISH
}

/** The language that a window starts in: the last one used here, or else the system's. */
export function startLanguage(system: string): string {
    try {
        return languageOf(localStorage.getItem(STORAGE_KEY) ?? '', system)
    } catch {
        return system
    }
}

export function language(): string {
    return i18n.locale || ENGLISH
}

/** Whether the window's language is written from right to left. */
export function isRtl(lang = language()): boolean {
    return RTL.has(lang.split('-')[0])
}

/**
 * A name or a value that keeps its own order inside a right-to-left sentence or list: in an
 * isolate (U+2068 … U+2069). A left-to-right page gets the text unchanged.
 */
export function isolate(text: string): string {
    return isRtl() ? `\u2068${text}\u2069` : text
}

/**
 * The `dir` for a file's name: its own direction on a right-to-left page, so that "a (1).pdf"
 * keeps its order. A left-to-right page gives none.
 */
export function nameDir(): 'auto' | undefined {
    return isRtl() ? 'auto' : undefined
}

/**
 * The language for the browser's own formatting: the window's language, or English for the test
 * language, which no browser knows. Arabic asks for Western digits, as the app's sizes, ports
 * and options have.
 */
export function locale(lang = language()): string {
    if (lang === PSEUDO) return ENGLISH
    return lang.split('-')[0] === 'ar' ? `${lang}-u-nu-latn` : lang
}

/**
 * Puts each plain value of the messages in an isolate (U+2068 … U+2069), so that a path or a
 * name inside a right-to-left sentence keeps its own order: "/a/b" would else show as "a/b/".
 * A message with a value and no letter of its own ("{a}، {b}") starts with U+200F (right-to-left
 * mark), as an isolate takes its direction from a letter and would else leave it left to right.
 */
export function isolateValues(messages: Messages): Messages {
    return Object.fromEntries(
        Object.entries(messages).map(([id, message]) => [id, isolated(message)])
    ) as Messages
}

const LETTER = /\p{L}/u
const TAG = /<\/?\d+>/g

/** Whether a message has a plain value and no letter: tags and values give none, a plural does. */
function needsMark(message: unknown[]): boolean {
    const hasValue = message.some((t) => Array.isArray(t) && t[1] === undefined)
    const hasLetter = message.some((t) =>
        Array.isArray(t) ? t[1] !== undefined : LETTER.test(String(t).replace(TAG, ''))
    )
    return hasValue && !hasLetter
}

function isolated(message: unknown, top = true): unknown {
    if (!Array.isArray(message)) return message
    const mark: unknown[] = top && needsMark(message) ? ['\u200F'] : []
    return mark.concat(
        message.flatMap((token: unknown) => {
            if (!Array.isArray(token)) return [token]
            const [name, type, forms] = token
            if (type === undefined) return ['\u2068', token, '\u2069']
            if (typeof forms !== 'object' || forms === null) return [token]
            return [
                [
                    name,
                    type,
                    Object.fromEntries(
                        Object.entries(forms).map(([form, text]) => [form, isolated(text, false)])
                    ),
                ],
            ]
        })
    )
}

/**
 * Loads a language and makes it the window's, before the app loads (src/boot.ts). A language
 * without a catalog gives English. The page's `lang` follows, for the fonts and line breaks of
 * the language; a right-to-left language also sets the page's `dir`.
 */
export async function activateLanguage(lang: string): Promise<void> {
    const path = (l: string) => `../locales/${l}/app.po`
    const load = catalogs[path(lang)] ?? catalogs[path(ENGLISH)]
    const { messages } = await load()
    if (isRtl(lang)) {
        i18n.loadAndActivate({
            locale: lang,
            locales: locale(lang),
            messages: isolateValues(messages),
        })
        document.documentElement.dir = 'rtl'
    } else {
        i18n.loadAndActivate({ locale: lang, messages })
    }
    document.documentElement.lang = lang === PSEUDO ? ENGLISH : lang
}

/**
 * Makes `lang` the language that the next window starts in, and loads this window again in it.
 * It does nothing when the window is in that language already.
 */
export function switchLanguage(lang: string): void {
    if (lang === language()) return
    try {
        localStorage.setItem(STORAGE_KEY, lang)
    } catch {
        return
    }
    window.location.reload()
}
