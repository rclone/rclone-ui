import {
    Button,
    Checkbox,
    CheckboxGroup,
    cn,
    Input,
    Radio,
    RadioGroup,
    Switch,
} from '@heroui/react'
import { t } from '@lingui/core/macro'
import { Plus as PlusIcon, Xmark as XmarkIcon } from '@zappicon/react'
import { startTransition, useRef, useState } from 'react'
import { Kind, type OptionValue } from '../../lib/catalog'
import type { FlagValue } from '../../types/rclone'
import { itemsOf } from './operation/optionBinding'
import {
    type AvailableOption,
    boolOf,
    choiceOf,
    flagsOf,
    textOf,
    toOptionValue,
    type Widget,
} from './optionValues'

type WidgetProps = {
    option: AvailableOption
    /** The value in the JSON. Undefined when the option is unset, or when the widget can't show it. */
    value: FlagValue | undefined
    /** The value that applies while the option is unset. */
    fallback: OptionValue
    set: (value: FlagValue | undefined) => void
    labelledBy: string
}

export function OptionWidget({ widget, ...props }: WidgetProps & { widget: Widget }) {
    switch (widget) {
        case 'switch':
            return <SwitchWidget {...props} />
        case 'choice':
            return <ChoiceWidget {...props} />
        case 'flags':
            return <FlagsWidget {...props} />
        case 'list':
            return <ListWidget {...props} />
        case 'text':
            return <TextWidget {...props} />
        default: {
            const _exhaustive: never = widget
            return _exhaustive
        }
    }
}

const PLAIN_TEXT = {
    autoCapitalize: 'off',
    autoComplete: 'off',
    autoCorrect: 'off',
    spellCheck: 'false',
} as const

const FIELD = { inputWrapper: 'h-9', input: 'font-mono text-small' }

function SwitchWidget({ value, fallback, set, labelledBy }: WidgetProps) {
    return (
        <Switch
            size="sm"
            aria-labelledby={labelledBy}
            isSelected={boolOf(value ?? fallback) ?? false}
            onValueChange={set}
            classNames={{ wrapper: 'me-0' }}
        />
    )
}

function withDefault(value: string, isDefault: boolean): string {
    return isDefault
        ? t({
              message: `${value} (default)`,
              comment: 'A value of an option: the one that applies while the option is not set.',
          })
        : value
}

function ChoiceWidget({ option, value, fallback, set, labelledBy }: WidgetProps) {
    const standard = choiceOf(option, fallback)
    return (
        <RadioGroup
            aria-labelledby={labelledBy}
            value={choiceOf(option, value ?? fallback) ?? null}
            onValueChange={(choice) => set(toOptionValue(choice, option.kind))}
            classNames={{ wrapper: 'gap-2.5' }}
        >
            {option.choices.map((choice) => {
                const name = withDefault(choice.value || NO_VALUE, choice.value === standard)
                return (
                    <Radio
                        key={choice.value}
                        value={choice.value}
                        description={choice.help ? name : undefined}
                        classNames={{
                            label: cn('text-small', !choice.help && 'font-mono'),
                            description: 'font-mono text-tiny [overflow-wrap:anywhere]',
                        }}
                    >
                        {choice.help || name}
                    </Radio>
                )
            })}
        </RadioGroup>
    )
}

// rclone names the empty set of flags None or Off.
const NO_FLAGS = /^(none|off)$/i

function FlagsWidget({ option, value, fallback, set, labelledBy }: WidgetProps) {
    const picked = flagsOf(option, value ?? fallback) ?? []
    const none = option.choices.find((choice) => NO_FLAGS.test(choice.value))?.value
    const pick = (next: string[]) => {
        const added = next.find((flag) => !picked.includes(flag))
        const kept =
            none !== undefined && added === none ? [none] : next.filter((flag) => flag !== none)
        const flags = option.choices
            .map((choice) => choice.value)
            .filter((flag) => kept.includes(flag))
        set(flags.length > 0 ? flags.join(',') : none)
    }
    return (
        <CheckboxGroup
            aria-labelledby={labelledBy}
            value={picked}
            onValueChange={pick}
            classNames={{ wrapper: 'grid grid-cols-2 gap-x-3 gap-y-1.5' }}
        >
            {option.choices.map((choice) => (
                <Checkbox
                    key={choice.value}
                    value={choice.value}
                    size="sm"
                    classNames={{ base: 'max-w-none', label: 'font-mono text-tiny truncate' }}
                >
                    {choice.value}
                </Checkbox>
            ))}
        </CheckboxGroup>
    )
}

const LINE_BREAK = /\r\n|\r|\n/

function ListWidget({ value, fallback, set, labelledBy }: WidgetProps) {
    const [draft, setDraft] = useState('')
    const input = useRef<HTMLInputElement>(null)
    const items = itemsOf(value ?? fallback)
    const add = (texts: string[]) => {
        const next = [...items]
        for (const text of texts) {
            const item = text.trim()
            if (item !== '' && !next.includes(item)) next.push(item)
        }
        if (next.length > items.length) set(next)
    }
    const addDraft = () => {
        add([draft])
        setDraft('')
    }
    const remove = (index: number) => {
        const next = items.filter((_, i) => i !== index)
        set(next.length > 0 ? next : undefined)
        input.current?.focus()
    }
    return (
        <div className="flex flex-col gap-2">
            <Input
                ref={input}
                autoFocus={true}
                aria-labelledby={labelledBy}
                placeholder={t`Add a value`}
                description={t`Press Enter to add it. Paste several lines to add each one.`}
                value={draft}
                onValueChange={setDraft}
                onBlur={addDraft}
                onKeyDown={(e) => {
                    if (e.key === 'Enter') addDraft()
                    else if (e.key === 'Escape' && draft !== '') setDraft('')
                    else if ('continuePropagation' in e) e.continuePropagation()
                }}
                onPaste={(e) => {
                    const text = e.clipboardData.getData('text/plain')
                    if (!LINE_BREAK.test(text)) return
                    e.preventDefault()
                    add(text.split(LINE_BREAK))
                }}
                endContent={
                    <Button
                        isIconOnly={true}
                        size="sm"
                        variant="light"
                        aria-label={t`Add`}
                        className="-me-2"
                        onPress={addDraft}
                    >
                        <PlusIcon className="size-4" />
                    </Button>
                }
                classNames={{ ...FIELD, input: `${FIELD.input} placeholder:font-sans` }}
                {...PLAIN_TEXT}
            />
            {items.length > 0 && (
                <ul className="flex flex-col divide-y divide-divider rounded-medium bg-default-100">
                    {items.map((item, index) => (
                        <li key={item} className="flex items-center gap-2 ps-3 pe-1">
                            <span className="flex-1 min-w-0 py-1.5 font-mono text-tiny [overflow-wrap:anywhere]">
                                {item}
                            </span>
                            <button
                                type="button"
                                aria-label={t`Remove ${item}`}
                                onClick={() => remove(index)}
                                className="grid rounded-full place-items-center size-6 shrink-0 text-default-500 transition-colors hover:bg-danger/15 hover:text-danger focus-visible:outline-2 focus-visible:outline-focus"
                            >
                                <XmarkIcon className="size-3.5" />
                            </button>
                        </li>
                    ))}
                </ul>
            )}
        </div>
    )
}

const BARE_NUMBER = /^\d+(\.\d+)?$/

function hintOf(option: AvailableOption, text: string): string | undefined {
    const choice = option.choices.find((c) => c.value === text && c.help)
    if (choice) return choice.help
    if (!BARE_NUMBER.test(text) || Number(text) === 0) return undefined
    if (option.kind === Kind.KindSize) return t`A number without a unit is in KiB.`
    if (option.kind === Kind.KindDuration) return t`A number without a unit is in seconds.`
    return undefined
}

function TextWidget({ option, value, fallback, set, labelledBy }: WidgetProps) {
    const [draft, setDraft] = useState<string>()
    const saved = value === undefined ? '' : (textOf(value) ?? '')
    const text = draft ?? saved
    // The write is a transition, so the draft goes in the same render as the new value.
    const settle = () => startTransition(() => setDraft(undefined))
    const commit = () => {
        if (draft === undefined) return
        const next = draft.trim()
        if (next !== saved) set(next === '' ? undefined : toOptionValue(next, option.kind))
        settle()
    }
    const picks = option.choices.filter((choice) => choice.value !== '')
    return (
        <div className="flex flex-col gap-2.5">
            <Input
                autoFocus={true}
                aria-labelledby={labelledBy}
                placeholder={textOf(fallback)}
                description={hintOf(option, text.trim())}
                value={text}
                onValueChange={setDraft}
                onBlur={commit}
                onKeyDown={(e) => {
                    if (e.key === 'Enter') commit()
                    else if (e.key === 'Escape' && draft !== undefined) setDraft(undefined)
                    else if ('continuePropagation' in e) e.continuePropagation()
                }}
                classNames={FIELD}
                {...PLAIN_TEXT}
            />
            {picks.length > 0 && (
                <div className="flex flex-wrap gap-1.5">
                    {picks.map((choice) => (
                        <Button
                            key={choice.value}
                            size="sm"
                            radius="full"
                            variant="flat"
                            color={choice.value === text.trim() ? 'primary' : 'default'}
                            onPress={() => {
                                set(toOptionValue(choice.value, option.kind))
                                settle()
                            }}
                            className="h-6 min-w-0 px-2.5 font-mono text-tiny"
                        >
                            {choice.value}
                        </Button>
                    ))}
                </div>
            )}
        </div>
    )
}

const NO_VALUE = t({
    message: 'No Value',
    comment: "An empty choice in a list of an option's values.",
})
