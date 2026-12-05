import {
    Button,
    Chip,
    cn,
    Popover,
    PopoverContent,
    PopoverTrigger,
    ScrollShadow,
    Tooltip,
} from '@heroui/react'
import { t } from '@lingui/core/macro'
import { type ComponentProps, type ReactNode, useId, useState } from 'react'
import { Kind, type OptionValue } from '../../lib/catalog'
import type { FlagValue } from '../../types/rclone'
import { type AvailableOption, boolOf, canShow, widgetOf } from './optionValues'
import { OptionWidget } from './optionWidgets'

/** A chip that opens a popover with a control for the option's value. */
export function OptionChip({
    option,
    value,
    fallback,
    isDisabled,
    set,
}: {
    option: AvailableOption
    value: FlagValue | undefined
    /** The value that applies while the option is unset. */
    fallback: OptionValue
    isDisabled: boolean
    set: (value: FlagValue | undefined) => void
}) {
    const [isOpen, setIsOpen] = useState(false)
    const nameId = useId()
    const widget = widgetOf(option)
    const isSet = value !== undefined
    const shown = isSet && canShow(option, value) ? value : undefined
    const control = (
        <OptionWidget
            widget={widget}
            option={option}
            value={shown}
            fallback={fallback}
            set={set}
            labelledBy={nameId}
        />
    )
    return (
        <Popover isOpen={isOpen && !isDisabled} onOpenChange={setIsOpen} placement="bottom-start">
            <OptionTip option={option} isDisabled={isOpen}>
                <div>
                    <PopoverTrigger>
                        <ChipFace
                            option={option}
                            isSet={isSet}
                            summary={isSet ? summaryOf(option, value) : undefined}
                            isDisabled={isDisabled}
                        />
                    </PopoverTrigger>
                </div>
            </OptionTip>
            <PopoverContent
                aria-labelledby={nameId}
                className="items-stretch p-0 overflow-hidden w-80 rounded-large"
            >
                <ScrollShadow className="flex flex-col gap-3 p-3.5 max-h-[min(32rem,calc(100vh-6rem))]">
                    <div className="flex items-start gap-3">
                        <div className="flex flex-col flex-1 min-w-0 gap-1">
                            <p
                                id={nameId}
                                className="font-mono font-semibold text-small [overflow-wrap:anywhere]"
                            >
                                {option.name}
                            </p>
                            {option.help && (
                                <p className="text-tiny text-default-500">{option.help}</p>
                            )}
                        </div>
                        {widget === 'switch' && control}
                    </div>
                    {isSet && shown === undefined && <Unreadable value={value} />}
                    {widget !== 'switch' && control}
                    {isSet && (
                        <Button
                            size="sm"
                            variant="light"
                            color="danger"
                            className="self-end"
                            onPress={() => {
                                set(undefined)
                                setIsOpen(false)
                            }}
                        >
                            {t({
                                message: 'Remove',
                                comment: 'Button: takes the option out of the group.',
                            })}
                        </Button>
                    )}
                </ScrollShadow>
            </PopoverContent>
        </Popover>
    )
}

/** A chip that adds the option with its default value, or takes it out. */
export function ToggleChip({
    option,
    isSet,
    isDisabled,
    onPress,
}: {
    option: AvailableOption
    isSet: boolean
    isDisabled: boolean
    onPress: () => void
}) {
    return (
        <OptionTip option={option}>
            <ChipFace
                option={option}
                isSet={isSet}
                summary={undefined}
                isDisabled={isDisabled}
                onClick={onPress}
            />
        </OptionTip>
    )
}

function summaryOf(option: AvailableOption, value: FlagValue): string {
    if (option.kind === Kind.KindBool) {
        const on = boolOf(value)
        if (on === true) {
            return t({
                message: 'on',
                context: 'option value',
                comment: 'After the name of an option that is turned on.',
            })
        }
        if (on === false) {
            return t({
                message: 'off',
                context: 'option value',
                comment: 'After the name of an option that is turned off.',
            })
        }
    }
    if (Array.isArray(value)) return String(value.length)
    if (typeof value === 'string' && value !== '') return value
    return JSON.stringify(value)
}

function ChipFace({
    option,
    isSet,
    summary,
    ...props
}: {
    option: AvailableOption
    isSet: boolean
    summary: string | undefined
} & Omit<ComponentProps<typeof Chip>, 'children'>) {
    return (
        <Chip
            {...props}
            as="button"
            size="sm"
            variant="flat"
            color={isSet ? 'primary' : 'default'}
            classNames={{
                base: cn(
                    'max-w-full transition-colors duration-150',
                    isSet
                        ? 'shadow-[inset_0_0_0_1px_hsl(var(--heroui-primary)/0.6)] text-primary-700 dark:text-primary-400'
                        : 'bg-default-100 text-default-700 hover:bg-default-200'
                ),
                content: 'flex min-w-0 cursor-pointer! font-mono text-tiny',
            }}
        >
            {option.name}
            {summary !== undefined && (
                <span className="truncate opacity-70 max-w-32 ms-1">· {summary}</span>
            )}
        </Chip>
    )
}

function OptionTip({
    option,
    children,
    ...props
}: { option: AvailableOption; children: ReactNode } & Pick<
    ComponentProps<typeof Tooltip>,
    'isDisabled'
>) {
    return (
        <Tooltip
            {...props}
            content={
                <div className="flex flex-col w-full gap-1 overflow-y-auto max-w-52 max-h-80 overscroll-y-none">
                    <p className="sticky top-0 font-mono font-bold truncate bg-foreground shrink-0">
                        {option.name}
                    </p>
                    <p>{option.help}</p>
                </div>
            }
            delay={500}
            closeDelay={0}
            className="pt-1.5 max-w-52"
            color="foreground"
        >
            {children}
        </Tooltip>
    )
}

function Unreadable({ value }: { value: FlagValue }) {
    return (
        <div className="flex flex-col gap-1.5 p-2.5 rounded-medium bg-warning-50 text-warning-700 dark:bg-warning-500/10 dark:text-warning-400">
            <p className="text-tiny">
                {t`The JSON has a value that can’t be shown here. A change replaces it.`}
            </p>
            <pre className="font-mono whitespace-pre-wrap text-tiny [overflow-wrap:anywhere]">
                {JSON.stringify(value)}
            </pre>
        </div>
    )
}
