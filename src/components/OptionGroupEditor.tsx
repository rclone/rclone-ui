import { Textarea } from '@heroui/react'
import { t } from '@lingui/core/macro'
import { startTransition, useMemo, useRef } from 'react'
import type { OptionValue } from '../../lib/catalog'
import { replaceSmartQuotes } from '../../lib/format'
import type { FlagValue } from '../../types/rclone'
import MetadataMapper from './MetadataMapper'
import { OptionChip, ToggleChip } from './OptionChip'
import { typeEnter, typeQuote } from './optionsTyping'
import { type AvailableOption, defaultValue, parseOptions, toOptionValue } from './optionValues'

export default function OptionGroupEditor({
    label,
    optionsJson,
    setOptionsJson,
    globalOptions,
    availableOptions,
    mapperPaths,
    mapperRemoteOverrides,
    refusal,
}: {
    label?: string
    optionsJson: string
    setOptionsJson: (value: string) => void
    globalOptions: Record<string, OptionValue>
    availableOptions: AvailableOption[]
    mapperPaths?: { source?: string; destination?: string }
    mapperRemoteOverrides?: Record<string, Record<string, FlagValue>>
    refusal?: string
}) {
    const lastGood = useRef<Record<string, FlagValue>>({})
    const current = useMemo(() => {
        const parsed = parseOptions(optionsJson)
        if (parsed) lastGood.current = parsed
        return parsed
    }, [optionsJson])
    const isJsonValid = current !== undefined
    const options = current ?? lastGood.current
    const mapper = current?.metadata_mapper
    const optionsProblem = current ? refusal : undefined

    const write = (next: Record<string, unknown>) =>
        startTransition(() => setOptionsJson(JSON.stringify(next, null, 2)))

    const fallbackOf = (option: AvailableOption) =>
        globalOptions[option.name] ?? defaultValue(option)

    // The metadata mapper above edits the mapper's value, so its chip only adds or removes it.
    const toggleMapper = (option: AvailableOption) => {
        if (options.metadata_mapper !== undefined) {
            write({ ...options, metadata_mapper: undefined })
            return
        }
        write({
            ...options,
            metadata_mapper: toOptionValue(fallbackOf(option), option.kind),
            metadata: true,
        })
    }

    return (
        <div className="flex flex-col gap-4">
            {mapper !== undefined && (
                <MetadataMapper
                    value={mapper as FlagValue}
                    paths={mapperPaths}
                    remoteOverrides={mapperRemoteOverrides}
                    onChange={(nextValue) =>
                        setOptionsJson(
                            JSON.stringify({ ...current, metadata_mapper: nextValue }, null, 2)
                        )
                    }
                />
            )}
            <div className="flex flex-row gap-3 h-[355px]">
                <div className="w-1/2">
                    <Textarea
                        classNames={{
                            base: 'w-full h-full',
                            inputWrapper:
                                'h-full! ring-0! outline-offset-0! outline-0! rounded-xl shadow-none bg-default-100/80 data-[hover=true]:bg-default-100 group-data-[focus=true]:bg-default-100',
                            input: 'font-mono text-small leading-relaxed',
                            label: 'font-medium text-default-500',
                        }}
                        label={label || t`Options as JSON`}
                        description={t`Type here, or tap an option on the right to add it.`}
                        value={optionsJson}
                        onValueChange={(value) => {
                            setOptionsJson(replaceSmartQuotes(value))
                        }}
                        onKeyDown={(e) => {
                            const field = e.currentTarget
                            if (e.key === 'Tab') {
                                e.preventDefault()
                                const text = field.value
                                const cursorPosition = field.selectionStart

                                const lineStart = text.lastIndexOf('\n', cursorPosition - 1) + 1
                                const lineEnd = text.indexOf('\n', cursorPosition)
                                const actualLineEnd = lineEnd === -1 ? text.length : lineEnd
                                const lineText = text.slice(lineStart, actualLineEnd)
                                const relCursor = cursorPosition - lineStart

                                const quoteIndices: number[] = []
                                for (let i = 0; i < lineText.length; i++) {
                                    if (
                                        lineText[i] === '"' &&
                                        (i === 0 || lineText[i - 1] !== '\\')
                                    ) {
                                        quoteIndices.push(i)
                                    }
                                }

                                if (quoteIndices.length >= 3) {
                                    const [startKey, endKey, startValue] = quoteIndices
                                    if (relCursor > startKey && relCursor <= endKey) {
                                        const next = lineStart + startValue + 1
                                        field.selectionStart = next
                                        field.selectionEnd = next
                                        return
                                    }
                                }

                                const newText = `${text.slice(0, cursorPosition)}  ${text.slice(cursorPosition)}`
                                setOptionsJson(newText)
                                field.value = newText
                                field.selectionStart = cursorPosition + 2
                                field.selectionEnd = cursorPosition + 2
                                return
                            }
                            if (e.key !== '"' && e.key !== 'Enter') return
                            const type = e.key === '"' ? typeQuote : typeEnter
                            const edit = type(field.value, field.selectionStart, field.selectionEnd)
                            if (!edit) return
                            e.preventDefault()
                            if (edit.text !== field.value) {
                                setOptionsJson(edit.text)
                                field.value = edit.text
                            }
                            field.selectionStart = edit.cursor
                            field.selectionEnd = edit.cursor
                        }}
                        autoCapitalize="off"
                        autoComplete="off"
                        autoCorrect="off"
                        spellCheck="false"
                        isInvalid={!isJsonValid || !!optionsProblem}
                        errorMessage={isJsonValid ? optionsProblem : t`Invalid JSON`}
                        disableAutosize={true}
                        rows={12}
                        size="lg"
                        onClear={() => {
                            setOptionsJson(JSON.stringify({}, null, 2))
                        }}
                        data-focus-visible="false"
                    />
                </div>

                <div className="flex flex-row flex-wrap items-start content-start justify-start w-1/2 p-0.5 overflow-y-auto gap-x-2 gap-y-2 rounded-medium">
                    {availableOptions.map((option) =>
                        option.name === 'metadata_mapper' ? (
                            <ToggleChip
                                key={option.name}
                                option={option}
                                isSet={options[option.name] !== undefined}
                                isDisabled={!isJsonValid}
                                onPress={() => toggleMapper(option)}
                            />
                        ) : (
                            <OptionChip
                                key={option.name}
                                option={option}
                                value={options[option.name]}
                                fallback={fallbackOf(option)}
                                isDisabled={!isJsonValid}
                                set={(value) => write({ ...options, [option.name]: value })}
                            />
                        )
                    )}
                </div>
            </div>
        </div>
    )
}
