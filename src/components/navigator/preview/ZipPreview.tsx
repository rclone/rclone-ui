import { cn, ScrollShadow } from '@heroui/react'
import { plural, t } from '@lingui/core/macro'
import { useQuery } from '@tanstack/react-query'
import { useVirtualizer } from '@tanstack/react-virtual'
import { Folder as FolderIcon } from '@zappicon/react'
import { type ReactNode, useCallback, useMemo, useRef } from 'react'
import { compareText, formatBytes, formatNumber } from '../../../../lib/format'
import FileIcon from '../FileIcon'
import { PreviewError, PreviewLoading, type PreviewViewerProps } from './previewStates'
import { rangeReader, readZipDirectory, type ZipItem } from './zip'

const HEADER_HEIGHT = 36
const ROW_HEIGHT = 44
const GROUP_GAP = 16

// macOS adds this folder for the files' extended attributes, and hides it when it extracts.
const MACOS_METADATA = '__MACOSX/'

type Line =
    | { kind: 'folder'; key: string; path: string; count: number }
    | { kind: 'file'; key: string; name: string; size: number; first: boolean; last: boolean }

function toListing(items: readonly ZipItem[]): { lines: Line[]; files: number; bytes: number } {
    const folders = new Map<string, { key: string; name: string; size: number }[]>()
    let bytes = 0
    items.forEach((item, index) => {
        if (item.isDir || item.path.startsWith(MACOS_METADATA)) return
        const slash = item.path.lastIndexOf('/')
        const folder = item.path.slice(0, slash + 1)
        let files = folders.get(folder)
        if (!files) {
            files = []
            folders.set(folder, files)
        }
        files.push({ key: String(index), name: item.path.slice(slash + 1), size: item.size })
        bytes += item.size
    })

    const lines: Line[] = []
    let count = 0
    for (const [folder, files] of [...folders].sort(([a], [b]) => compareText(a, b))) {
        files.sort((a, b) => compareText(a.name, b.name))
        if (folder) {
            lines.push({
                kind: 'folder',
                key: folder,
                path: folder.slice(0, -1),
                count: files.length,
            })
        }
        files.forEach((file, i) => {
            lines.push({ kind: 'file', ...file, first: i === 0, last: i === files.length - 1 })
        })
        count += files.length
    }
    return { lines, files: count, bytes }
}

function lineHeight(line: Line, hasNext: boolean): number {
    if (line.kind === 'folder') return HEADER_HEIGHT
    return (
        ROW_HEIGHT +
        (line.first ? 1 : 0) +
        (line.last ? 1 : 0) +
        (line.last && hasNext ? GROUP_GAP : 0)
    )
}

function FolderHeader({ path, count }: { path: string; count: number }) {
    return (
        <div className="flex items-center h-9 gap-2 px-1">
            <FolderIcon className="size-4 shrink-0 text-default-400" />
            <h3 className="text-[13px] font-semibold truncate" title={path}>
                {path}
            </h3>
            <span className="rounded-full bg-default-200/70 px-2 py-0.5 text-[11px] font-medium text-default-600 tabular-nums">
                {formatNumber(count)}
            </span>
        </div>
    )
}

function FileRow({
    name,
    size,
    first,
    last,
}: {
    name: string
    size: number
    first: boolean
    last: boolean
}) {
    return (
        <div
            className={cn(
                'overflow-hidden border-x border-divider',
                first && 'border-t rounded-t-xl',
                last && 'border-b rounded-b-xl'
            )}
        >
            <div
                className={cn(
                    'flex items-center h-11 gap-2.5 px-3 bg-content1',
                    !last && 'border-b border-divider'
                )}
            >
                <FileIcon entry={{ key: name, name, isDir: false, fullPath: name }} size="md" />
                <span className="flex-1 text-[13px] truncate" title={name}>
                    {name}
                </span>
                <span className="text-xs text-default-400 shrink-0 tabular-nums">
                    {formatBytes(size, { maximumFractionDigits: 1 })}
                </span>
            </div>
        </div>
    )
}

function ZipList({ lines }: { lines: Line[] }) {
    const scrollRef = useRef<HTMLDivElement>(null)
    const getItemKey = useCallback((i: number) => lines[i].key, [lines])
    const virtualizer = useVirtualizer({
        count: lines.length,
        getScrollElement: () => scrollRef.current,
        estimateSize: (i) => lineHeight(lines[i], i < lines.length - 1),
        getItemKey,
        overscan: 10,
    })

    return (
        <ScrollShadow ref={scrollRef} className="flex-1 min-h-0 px-5 pb-6">
            <div className="relative w-full" style={{ height: virtualizer.getTotalSize() }}>
                {virtualizer.getVirtualItems().map((item) => {
                    const line = lines[item.index]
                    return (
                        <div
                            key={item.key}
                            className="absolute top-0 left-0 w-full"
                            style={{ height: item.size, transform: `translateY(${item.start}px)` }}
                        >
                            {line.kind === 'folder' ? (
                                <FolderHeader path={line.path} count={line.count} />
                            ) : (
                                <FileRow
                                    name={line.name}
                                    size={line.size}
                                    first={line.first}
                                    last={line.last}
                                />
                            )}
                        </div>
                    )
                })}
            </div>
        </ScrollShadow>
    )
}

/** Lists the files in a ZIP archive. It reads only the list at the end of the archive. */
export default function ZipPreview({
    url,
    size,
    onDownload,
    fallback,
}: PreviewViewerProps & { size: number | undefined; fallback: ReactNode }) {
    const directory = useQuery({
        queryKey: ['zip', 'directory', url, size],
        queryFn: ({ signal }) => readZipDirectory(rangeReader(url ?? '', signal), size ?? 0),
        enabled: url !== null && size !== undefined,
        retry: false,
        refetchOnWindowFocus: false,
        refetchOnReconnect: false,
    })
    const listing = useMemo(
        () => (directory.data ? toListing(directory.data) : null),
        [directory.data]
    )

    if (size === undefined || directory.data === null) return fallback
    if (directory.error) {
        return <PreviewError message={directory.error.message} onDownload={onDownload} />
    }
    if (!listing) return <PreviewLoading />

    if (listing.files === 0) {
        return (
            <div className="flex items-center justify-center h-full p-6 text-sm text-default-500">
                {t`This archive is empty.`}
            </div>
        )
    }

    const files = listing.files
    const unpacked = formatBytes(listing.bytes, { maximumFractionDigits: 1 })
    return (
        <div className="flex flex-col w-full h-full">
            <p className="px-5 pt-4 pb-3 text-xs shrink-0 text-default-500 tabular-nums">
                {plural(files, { one: '# file', other: '# files' })}
                {' · '}
                {t({
                    message: `${unpacked} uncompressed`,
                    comment:
                        'The total size of the files in a ZIP archive once they are extracted.',
                })}
            </p>
            <ZipList lines={listing.lines} />
        </div>
    )
}
