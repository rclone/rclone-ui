import {
    Button,
    cn,
    Dropdown,
    DropdownItem,
    DropdownMenu,
    DropdownTrigger,
    Input,
    Tooltip,
} from '@heroui/react'
import { t } from '@lingui/core/macro'

import {
    AngleRightSmall as AngleRightSmallIcon,
    Check as CheckIcon,
    Folder as FolderIcon,
    Laptop as LaptopIcon,
    MoreHorizontalCircle as MoreHorizontalCircleIcon,
    Pen as PenIcon,
    Star as StarIcon,
} from '@zappicon/react'
import {
    type KeyboardEvent as ReactKeyboardEvent,
    useCallback,
    useEffect,
    useLayoutEffect,
    useRef,
    useState,
} from 'react'
import { flushSync } from 'react-dom'
import { isRtl, nameDir } from '../../../lib/i18n'
import {
    configNameOf,
    currentHost,
    formatRemote,
    joinLocalSegments,
    leadingSeparatorOf,
    localRootOf,
    localSegments,
} from '../../../lib/paths'
import { useRemotes } from '../../../lib/remotes'
import BackendIcon from '../BackendIcon'
import { TIP } from '../look/tip'
import { usePeek } from './peek'
import type { RemoteString } from './types'
import { getPathSegments } from './utils'

const CRUMB = cn(
    'flex items-center h-7 min-w-0 max-w-48 px-2 gap-1.5 rounded-lg text-[13px] outline-hidden',
    'transition-colors duration-100 hover:bg-default-100 dark:hover:bg-default-100/70',
    'focus-visible:ring-2 focus-visible:ring-primary'
)

/**
 * How many of the first folders go into the menu. The rest of the path then fits in the room:
 * the last folder, and before it as many folders as fit in full.
 */
function foldedCount({
    room,
    root,
    menu,
    folders,
}: {
    room: number
    root: number
    menu: number
    folders: number[]
}): number {
    const whole = folders.reduce((sum, width) => sum + width, root)
    if (folders.length < 2 || whole <= room) return 0
    let shown = 1
    let used = root + menu + folders[folders.length - 1]
    while (shown < folders.length - 1) {
        const next = folders[folders.length - 1 - shown]
        if (used + next > room) break
        used += next
        shown += 1
    }
    return folders.length - shown
}

function Chevron() {
    return (
        <AngleRightSmallIcon
            aria-hidden={true}
            className="size-3.5 shrink-0 text-default-300 dark:text-default-400 rtl:-scale-x-100"
        />
    )
}

export default function PathBreadcrumb({
    remote,
    path,
    pathInput,
    onNavigate,
    onPathInputChange,
    isReadOnly = false,
    className,
}: {
    remote: RemoteString
    path: string
    pathInput: string
    onNavigate: (path: string) => void
    onPathInputChange: (value: string) => void
    isReadOnly?: boolean
    className?: string
}) {
    const [isInputMode, setIsInputMode] = useState(false)
    const inputRef = useRef<HTMLInputElement>(null)

    const crumbs = useRef<HTMLDivElement>(null)
    const trail = useRef<HTMLElement>(null)
    const ruler = useRef<HTMLDivElement>(null)
    const [folded, setFolded] = useState(0)
    // The ruler holds the root, the menu button and each folder at its natural width.
    const fit = useCallback(() => {
        const room = trail.current
        const full = ruler.current
        if (!room || !full) return
        const [root, menu, ...folders] = [...full.children].map(
            (el) => el.getBoundingClientRect().width
        )
        setFolded(foldedCount({ room: room.getBoundingClientRect().width, root, menu, folders }))
    }, [])
    // After every render, because a new path can change the folders but not the ruler's width.
    useLayoutEffect(fit)
    // flushSync applies the new fit before the browser paints, so folders never look squeezed.
    useLayoutEffect(() => {
        const room = trail.current
        const full = ruler.current
        if (isInputMode || !room || !full) return
        const observer = new ResizeObserver(() => flushSync(fit))
        observer.observe(room)
        observer.observe(full)
        return () => observer.disconnect()
    }, [isInputMode, fit])

    const configName = remote ? configNameOf(remote) : null
    const remoteType = useRemotes().remotes.find((candidate) => candidate.name === configName)?.type

    const isRemote = remote !== 'UI_LOCAL_FS' && remote !== 'UI_FAVORITES'
    const absolute = isRemote && leadingSeparatorOf(currentHost()).test(path)
    const segments =
        remote === 'UI_LOCAL_FS'
            ? localSegments(path)
            : absolute
              ? ['/', ...getPathSegments(path)]
              : getPathSegments(path)
    const fold = segments.length > 1 ? Math.min(folded, segments.length - 1) : 0

    const peek = usePeek()
    const [fullPathRoom, setFullPathRoom] = useState<number | null>(null)
    useEffect(() => {
        const cut = [...(trail.current?.querySelectorAll('[data-crumb] .truncate') ?? [])].some(
            (el) => el.scrollWidth > el.clientWidth
        )
        let edge = isRtl() ? 0 : window.innerWidth
        for (let el = crumbs.current?.parentElement; el; el = el.parentElement) {
            if (getComputedStyle(el).overflowX !== 'visible') {
                const box = el.getBoundingClientRect()
                edge = isRtl() ? Math.max(edge, box.left) : Math.min(edge, box.right)
                break
            }
        }
        const box = crumbs.current?.getBoundingClientRect()
        const start = (isRtl() ? box?.right : box?.left) ?? 0
        setFullPathRoom(
            peek && !isInputMode && (fold > 0 || cut) ? Math.abs(edge - start) - 8 : null
        )
    }, [peek, isInputMode, fold])

    const handleSegmentClick = useCallback(
        (index: number) => {
            if (remote === 'UI_LOCAL_FS') {
                onNavigate(
                    index < 0
                        ? localRootOf(segments)
                        : joinLocalSegments(segments.slice(0, index + 1))
                )
            } else if (isRemote && remote) {
                const dir =
                    index < 0
                        ? ''
                        : absolute
                          ? `/${segments.slice(1, index + 1).join('/')}`
                          : segments.slice(0, index + 1).join('/')
                onNavigate(formatRemote(remote, dir))
            }
        },
        [segments, absolute, isRemote, onNavigate, remote]
    )

    const handleInputKeyDown = useCallback(
        (e: ReactKeyboardEvent<HTMLInputElement>) => {
            if (e.key === 'Enter') {
                const value = pathInput.trim()
                if (value) {
                    onNavigate(value)
                }
                setIsInputMode(false)
            } else if (e.key === 'Escape') {
                setIsInputMode(false)
            }
        },
        [pathInput, onNavigate]
    )

    const toggleInputMode = useCallback(() => {
        if (isReadOnly) return
        setIsInputMode((prev) => !prev)
    }, [isReadOnly])

    const handleConfirmInput = useCallback(() => {
        const value = pathInput.trim()
        if (value) {
            onNavigate(value)
        }
        setIsInputMode(false)
    }, [pathInput, onNavigate])

    useEffect(() => {
        if (isInputMode && inputRef.current) {
            inputRef.current.focus()
            inputRef.current.select()
        }
    }, [isInputMode])

    const renderRemoteIcon = () => {
        if (remote === 'UI_LOCAL_FS') {
            return <LaptopIcon className="size-4 shrink-0 text-default-500" />
        }
        if (remote === 'UI_FAVORITES') {
            return <StarIcon variant="filled" className="text-warning size-4 shrink-0" />
        }
        if (remote) {
            return (
                <BackendIcon
                    type={remoteType}
                    alt={remoteType}
                    className="size-4 shrink-0 rounded-[3px]"
                />
            )
        }
        return null
    }

    const remoteLabel =
        remote === 'UI_LOCAL_FS'
            ? t({
                  message: 'Local',
                  comment: 'The place in a path bar that stands for this computer.',
              })
            : remote === 'UI_FAVORITES'
              ? t`Favorites`
              : remote
    const atRoot = segments.length === 0

    const root = isReadOnly ? (
        <span className="flex items-center h-7 gap-1.5 px-2 font-semibold text-[13px] shrink-0">
            {renderRemoteIcon()}
            {remoteLabel}
        </span>
    ) : (
        <button
            type="button"
            title={remoteLabel ?? undefined}
            className={cn(
                CRUMB,
                'shrink-0',
                atRoot ? 'font-semibold' : 'font-medium text-default-600'
            )}
            onClick={() => handleSegmentClick(-1)}
            aria-current={atRoot ? 'location' : undefined}
        >
            {renderRemoteIcon()}
            <span className={cn('truncate max-w-40', !atRoot && '@max-lg:hidden')}>
                {remoteLabel}
            </span>
        </button>
    )

    const more = (
        <button
            type="button"
            aria-label={t`Folders above`}
            className={cn(CRUMB, 'text-default-500 px-1.5')}
        >
            <MoreHorizontalCircleIcon className="size-4" />
        </button>
    )

    const crumb = (segment: string, index: number) => {
        const isLast = index === segments.length - 1
        return (
            <span
                key={`${segment}-${index}`}
                data-crumb={true}
                className="flex items-center min-w-0"
            >
                <Chevron />
                <button
                    type="button"
                    title={segment}
                    className={cn(
                        CRUMB,
                        isLast
                            ? 'font-semibold text-foreground'
                            : 'text-default-500 hover:text-foreground'
                    )}
                    onClick={() => handleSegmentClick(index)}
                    aria-current={isLast ? 'location' : undefined}
                >
                    <span className="truncate" dir={nameDir()}>
                        {segment}
                    </span>
                </button>
            </span>
        )
    }

    return (
        <div
            ref={crumbs}
            className={cn('group/crumbs relative flex items-center min-w-0 gap-0.5', className)}
        >
            {fullPathRoom !== null && pathInput && (
                <span
                    aria-hidden={true}
                    style={{ maxWidth: fullPathRoom }}
                    className="absolute left-0 rtl:left-auto rtl:right-0 z-20 px-2 py-1 font-mono text-[13px] rounded-lg w-max wrap-anywhere pointer-events-none top-full bg-foreground text-background shadow-md"
                >
                    {pathInput}
                </span>
            )}
            {isInputMode ? (
                <Input
                    ref={inputRef}
                    value={pathInput}
                    onChange={(e) => onPathInputChange(e.target.value)}
                    onKeyDown={handleInputKeyDown}
                    onBlur={() => setIsInputMode(false)}
                    placeholder={t`Enter path`}
                    aria-label={t`Path`}
                    size="sm"
                    variant="flat"
                    radius="md"
                    classNames={{
                        base: 'flex-1',
                        input: 'text-[13px] font-mono',
                        inputWrapper: 'h-8 min-h-8',
                    }}
                    autoCapitalize="off"
                    autoComplete="off"
                    autoCorrect="off"
                    spellCheck="false"
                />
            ) : (
                <>
                    <nav
                        ref={trail}
                        aria-label={t`Path`}
                        className="flex items-center flex-1 min-w-0"
                    >
                        {root}
                        {fold > 0 && (
                            <span className="flex items-center shrink-0">
                                <Chevron />
                                <Dropdown placement="bottom-start">
                                    <DropdownTrigger>{more}</DropdownTrigger>
                                    <DropdownMenu
                                        aria-label={t`Folders above`}
                                        onAction={(key) => handleSegmentClick(Number(key))}
                                        items={segments
                                            .slice(0, fold)
                                            .map((segment, index) => ({ key: index, segment }))}
                                    >
                                        {({ key, segment }) => (
                                            <DropdownItem
                                                key={key}
                                                textValue={segment}
                                                startContent={
                                                    <FolderIcon
                                                        variant="filled"
                                                        className="size-4 text-sky-500"
                                                        style={{
                                                            marginInlineStart: Math.min(key, 6) * 8,
                                                        }}
                                                    />
                                                }
                                            >
                                                {segment}
                                            </DropdownItem>
                                        )}
                                    </DropdownMenu>
                                </Dropdown>
                            </span>
                        )}
                        {segments.map(crumb).slice(fold)}
                    </nav>
                    <div
                        aria-hidden={true}
                        className="absolute inset-0 invisible overflow-hidden pointer-events-none"
                    >
                        <div ref={ruler} className="flex items-center w-max">
                            {root}
                            <span className="flex items-center shrink-0">
                                <Chevron />
                                {more}
                            </span>
                            {segments.map(crumb)}
                        </div>
                    </div>
                </>
            )}

            {!isReadOnly && (
                <Tooltip
                    content={
                        isInputMode
                            ? t({
                                  message: 'Confirm',
                                  comment: 'Button: opens the path that was typed.',
                              })
                            : t`Edit path`
                    }
                    {...TIP}
                    closeDelay={0}
                >
                    <Button
                        isIconOnly={true}
                        size="sm"
                        variant="light"
                        radius="md"
                        aria-label={isInputMode ? t`Confirm path` : t`Edit path`}
                        onPress={isInputMode ? handleConfirmInput : toggleInputMode}
                        onMouseDown={isInputMode ? (e) => e.preventDefault() : undefined}
                        className="shrink-0 min-w-7 size-7"
                    >
                        {isInputMode ? (
                            <CheckIcon className="text-success size-4" />
                        ) : (
                            <PenIcon className="transition-opacity duration-150 opacity-0 size-3.5 text-default-500 group-hover/crumbs:opacity-100 group-focus-within/crumbs:opacity-100" />
                        )}
                    </Button>
                </Tooltip>
            )}
        </div>
    )
}
