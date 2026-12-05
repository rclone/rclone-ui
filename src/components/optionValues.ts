import { Kind, type Option, type OptionValue } from '../../lib/catalog'
import type { FlagValue } from '../../types/rclone'
import { isClosed } from './optionDialog'

export function parseOptions(text: string): Record<string, FlagValue> | undefined {
    let value: unknown
    try {
        value = JSON.parse(text)
    } catch {
        return undefined
    }
    if (value === null || typeof value !== 'object' || Array.isArray(value)) return undefined
    return value as Record<string, FlagValue>
}

export type AvailableOption = Pick<
    Option,
    'name' | 'help' | 'defaultText' | 'default' | 'kind' | 'choices' | 'exclusive'
>

const INT = /^-?(0|[1-9]\d*)$/
const FLOAT = /^-?(0|[1-9]\d*)(\.\d+)?([eE][+-]?\d+)?$/

export function toOptionValue(value: OptionValue, kind: Kind): FlagValue {
    if (Array.isArray(value)) return value
    if (kind === Kind.KindBool || kind === Kind.KindTristate) {
        if (value === 'true') return true
        if (value === 'false') return false
    }
    if (kind === Kind.KindInt && INT.test(value) && Number.isSafeInteger(Number(value))) {
        return Number(value)
    }
    if (kind === Kind.KindFloat && FLOAT.test(value) && Number.isFinite(Number(value))) {
        return Number(value)
    }
    return value
}

// An empty list is [], not "", so that its elements are typed as a list and not into one string.
export function defaultValue(option: AvailableOption): OptionValue {
    if (option.kind !== Kind.KindList) return option.defaultText
    const list: unknown = option.default
    return Array.isArray(list) ? list.map(String) : []
}

/** The control that edits an option's value. */
export type Widget = 'switch' | 'choice' | 'flags' | 'list' | 'text'

export function widgetOf(option: AvailableOption): Widget {
    switch (option.kind) {
        case Kind.KindBool:
            return 'switch'
        case Kind.KindList:
            return 'list'
        case Kind.KindFlags:
            return 'flags'
        case Kind.KindChoice:
        case Kind.KindTristate:
        case Kind.KindText:
        case Kind.KindInt:
        case Kind.KindFloat:
        case Kind.KindSize:
        case Kind.KindDuration:
        case Kind.KindTime:
        case Kind.KindFileMode:
        case Kind.KindBwTimetable:
        case Kind.$zero:
            return isClosed(option) ? 'choice' : 'text'
        default: {
            const _exhaustive: never = option.kind
            return _exhaustive
        }
    }
}

// The texts that Go's strconv.ParseBool reads, as rclone does.
const TRUE = new Set(['1', 't', 'T', 'TRUE', 'true', 'True'])
const FALSE = new Set(['0', 'f', 'F', 'FALSE', 'false', 'False'])

export function boolOf(value: FlagValue): boolean | undefined {
    if (typeof value === 'boolean') return value
    if (typeof value !== 'string') return undefined
    if (TRUE.has(value)) return true
    if (FALSE.has(value)) return false
    return undefined
}

/** The value as an input shows it, or undefined for a value that isn't text or a number. */
export function textOf(value: FlagValue): string | undefined {
    if (typeof value === 'string') return value
    if (typeof value === 'number') return String(value)
    return undefined
}

/** The choice that the value picks, as the choice spells it. rclone reads a choice in any case. */
export function choiceOf(option: AvailableOption, value: FlagValue): string | undefined {
    const text = typeof value === 'boolean' ? String(value) : textOf(value)
    if (text === undefined) return undefined
    const lower = text.toLowerCase()
    return option.choices.find((choice) => choice.value.toLowerCase() === lower)?.value
}

/** The flags that the value sets, or undefined when one of them isn't a choice. */
export function flagsOf(option: AvailableOption, value: FlagValue): string[] | undefined {
    if (typeof value !== 'string') return undefined
    const flags: string[] = []
    for (const name of value.split(',')) {
        if (name.trim() === '') continue
        const flag = choiceOf(option, name.trim())
        if (flag === undefined) return undefined
        flags.push(flag)
    }
    return flags
}

/** Whether the option's widget can show the value. */
export function canShow(option: AvailableOption, value: FlagValue): boolean {
    const widget = widgetOf(option)
    switch (widget) {
        case 'switch':
            return boolOf(value) !== undefined
        case 'choice':
            return choiceOf(option, value) !== undefined
        case 'flags':
            return flagsOf(option, value) !== undefined
        case 'list':
            return typeof value === 'string' || Array.isArray(value)
        case 'text':
            return textOf(value) !== undefined
        default: {
            const _exhaustive: never = widget
            return _exhaustive
        }
    }
}
