import { i18n, type Messages } from '@lingui/core'
import { afterEach, describe, expect, it } from 'vitest'
import { isolateValues, isRtl, locale, nameDir } from './i18n'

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

describe('end to end', () => {
    it('keeps a path in order inside an Arabic sentence', () => {
        i18n.loadAndActivate({
            locale: 'ar',
            messages: isolateValues({ x: ['حذف ', ['name'], '؟'] } as unknown as Messages),
        })
        expect(i18n._('x', { name: '/a/b' })).toBe('حذف \u2068/a/b\u2069؟')
    })
})
