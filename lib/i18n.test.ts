import { i18n, type Messages } from '@lingui/core'
import { afterEach, describe, expect, it } from 'vitest'
import { isolate, isolateValues, isRtl, locale, nameDir } from './i18n'

const ARABIC_INDIC = /[\u0660-\u0669]/

function use(lang: string) {
    i18n.loadAndActivate({ locale: lang, messages: {} })
}

afterEach(() => use('en'))

describe('isRtl and nameDir', () => {
    it('is true for Arabic only', () => {
        use('ar')
        expect(isRtl()).toBe(true)
        expect(nameDir()).toBe('auto')
        for (const lang of ['en', 'ca', 'es', 'zh-CN', 'pseudo']) {
            use(lang)
            expect(isRtl()).toBe(false)
        }
        expect(nameDir()).toBeUndefined()
    })
})

describe('locale', () => {
    it('asks for Western digits in Arabic', () => {
        use('ar')
        expect(locale()).toBe('ar-u-nu-latn')
        const text = new Intl.NumberFormat(locale()).format(1234)
        expect(text).toContain('1')
        expect(text).not.toMatch(ARABIC_INDIC)
    })

    it('asks for Western digits in a regional Arabic too', () => {
        use('ar-EG')
        expect(locale()).toBe('ar-EG-u-nu-latn')
        expect(isRtl()).toBe(true)
        expect(isRtl('ar-EG')).toBe(true)
        expect(isRtl('en')).toBe(false)
    })

    it('gives English for the test language and the language itself otherwise', () => {
        use('pseudo')
        expect(locale()).toBe('en')
        for (const lang of ['en', 'ca', 'es', 'zh-CN']) {
            use(lang)
            expect(locale()).toBe(lang)
        }
    })
})

describe('isolateValues', () => {
    const run = (m: unknown) => isolateValues({ x: m } as unknown as Messages).x as unknown

    it('leaves a plain string', () => {
        expect(run('Delete')).toBe('Delete')
    })

    it('puts the marks around a value', () => {
        expect(run(['Delete ', ['name'], '?'])).toEqual([
            'Delete ',
            '\u2068',
            ['name'],
            '\u2069',
            '?',
        ])
    })

    it('keeps a plural and isolates inside its forms', () => {
        const out = run([
            ['n', 'plural', { offset: 1, one: ['#', ' of ', ['name']], other: ['#'] }],
        ])
        expect(out).toEqual([
            [
                'n',
                'plural',
                { offset: 1, one: ['#', ' of ', '\u2068', ['name'], '\u2069'], other: ['#'] },
            ],
        ])
    })
})

describe('isolateValues, a message of values', () => {
    const run = (m: unknown) => isolateValues({ x: m } as unknown as Messages).x as unknown

    it('starts a message with no letter with a right-to-left mark', () => {
        expect(run([['a'], '، ', ['b']])).toEqual([
            '\u200F',
            '\u2068',
            ['a'],
            '\u2069',
            '، ',
            '\u2068',
            ['b'],
            '\u2069',
        ])
        expect(run(['<0>', ['a'], '</0>', '، ', ['b']])).toEqual([
            '\u200F',
            '<0>',
            '\u2068',
            ['a'],
            '\u2069',
            '</0>',
            '، ',
            '\u2068',
            ['b'],
            '\u2069',
        ])
        expect((run([['a']]) as unknown[])[0]).toBe('\u200F')
    })

    it('leaves a message with a letter without it', () => {
        expect((run([['a'], ' و ', ['b']]) as unknown[])[0]).toBe('\u2068')
    })

    it('leaves a plural without it', () => {
        const out = run([['n', 'plural', { one: [['a']], other: [['a'], '، ', ['b']] }], ['c']])
        expect((out as unknown[])[0]).toEqual([
            'n',
            'plural',
            {
                one: ['\u2068', ['a'], '\u2069'],
                other: ['\u2068', ['a'], '\u2069', '، ', '\u2068', ['b'], '\u2069'],
            },
        ])
    })
})

describe('end to end', () => {
    it('keeps a path in order inside an Arabic sentence', () => {
        i18n.loadAndActivate({
            locale: 'ar',
            messages: isolateValues({ x: ['حذف ', ['name'], '؟'] } as unknown as Messages),
        })
        expect(i18n._('x', { name: '/a/b' })).toBe('حذف \u2068/a/b\u2069؟')
    })
})

describe('isolate', () => {
    it('wraps the text in an isolate on a right-to-left page', () => {
        use('ar')
        expect(isolate('Dropbox')).toBe('\u2068Dropbox\u2069')
    })

    it('gives the text unchanged on a left-to-right page', () => {
        expect(isolate('Dropbox')).toBe('Dropbox')
    })
})
