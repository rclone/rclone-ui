import { Button, cn, DrawerBody, DrawerContent, Tooltip } from '@heroui/react'
import { t } from '@lingui/core/macro'
import { Trans } from '@lingui/react/macro'
import {
    CompressWide as CompressWideIcon,
    DownloadBracket as DownloadBracketIcon,
    ExpandWide as ExpandWideIcon,
    File as PlainFileIcon,
} from '@zappicon/react'
import {
    type ComponentType,
    type LazyExoticComponent,
    lazy,
    Suspense,
    useCallback,
    useState,
} from 'react'
import { formatErrorMessage, reportError } from '../../../../lib/errors'
import { formatBytes, formatDate, formatExactBytes } from '../../../../lib/format'
import { isRtl } from '../../../../lib/i18n'
import { openUrl, platform } from '../../../../lib/shell'
import ContentDrawer, { DrawerShellHeader } from '../../ContentDrawer'
import { TIP } from '../../look/tip'
import FileIcon, { extensionType, type FileType, fileTypeName } from '../FileIcon'
import type { Entry } from '../types'
import { getFileExtension } from '../utils'
import { canPlayHere, mediaUrl, useMediaUrl, useMimeType } from './media'
import {
    DOCUMENT_MAX,
    PreviewBoundary,
    PreviewError,
    PreviewLoading,
    PreviewNotice,
    type PreviewViewerProps,
} from './previewStates'
import { rtfToText } from './rtf'
import { SNIFF_BYTES, sniff } from './sniff'
import usePreviewBytes from './usePreviewBytes'

function FileTile({ entry, type }: { entry: Entry; type: FileType }) {
    return (
        <span className="grid size-16 place-items-center rounded-[18px] bg-content1 shadow-[0_0_0_1px_rgb(0_0_0/0.06),0_6px_16px_-4px_rgb(0_0_0/0.15)] dark:bg-default-100 dark:shadow-[0_0_0_1px_rgb(255_255_255/0.08)] [&>svg]:size-8">
            <FileIcon entry={entry} type={type} size="lg" />
        </span>
    )
}

const PdfPreview = lazy(() => import('./PdfPreview'))
const DocxPreview = lazy(() => import('./DocxPreview'))
const XlsxPreview = lazy(() => import('./XlsxPreview'))
const PptxPreview = lazy(() => import('./PptxPreview'))
const CodeMirrorPreview = lazy(() => import('./CodeMirrorPreview'))
const EmbeddedPreview = lazy(() => import('./EmbeddedPreview'))
const ZipPreview = lazy(() => import('./ZipPreview'))

const DOCUMENT_VIEWERS = {
    pdf: PdfPreview,
    docx: DocxPreview,
    xlsx: XlsxPreview,
    pptx: PptxPreview,
} satisfies Record<string, LazyExoticComponent<ComponentType<PreviewViewerProps>>>

type DocumentViewer = keyof typeof DOCUMENT_VIEWERS

type Viewer = DocumentViewer | 'text' | 'embedded' | 'zip' | 'image' | 'video' | 'audio'

function isDocument(viewer: Viewer): viewer is DocumentViewer {
    return Object.hasOwn(DOCUMENT_VIEWERS, viewer)
}

const VIEWER_BY_EXTENSION = new Map<string, Viewer>([
    ['pdf', 'pdf'],
    ['doc', 'docx'],
    ['docx', 'docx'],
    ['xls', 'xlsx'],
    ['xlsx', 'xlsx'],
    ['ppt', 'pptx'],
    ['pptx', 'pptx'],
    ['rtf', 'text'],
    ['csv', 'text'],
    ['pages', 'embedded'],
    ['numbers', 'embedded'],
    ['key', 'embedded'],
    ['odt', 'embedded'],
    ['ods', 'embedded'],
    ['odp', 'embedded'],
    ['zip', 'zip'],
])

// WebView2 and WebKitGTK can't decode these.
const MAC_ONLY_IMAGES = new Set(['heic', 'heif', 'tif', 'tiff'])

function viewerFor(ext: string): Viewer | null {
    const type = extensionType(ext)
    switch (type) {
        case 'image':
            return MAC_ONLY_IMAGES.has(ext) && platform() !== 'macos' ? null : 'image'
        case 'video':
        case 'audio':
            return canPlayHere(ext) ? type : null
        case 'text':
        case 'code':
        case 'config':
            return 'text'
        default:
            return VIEWER_BY_EXTENSION.get(ext) ?? null
    }
}

const DOWNLOAD = t({ message: 'Download', comment: 'Button: downloads the file.' })

function tooLargeWords(bytes: number): string {
    const size = formatBytes(bytes)
    const max = formatBytes(DOCUMENT_MAX)
    return t({
        message: `${size} (max: ${max})`,
        comment: 'The size of a file, and the largest size that the preview opens.',
    })
}

export default function PreviewDrawer({
    item,
    onClose,
}: {
    item: Entry | null
    onClose: () => void
}) {
    const [expanded, setExpanded] = useState(false)

    const ext = item ? getFileExtension(item.name) : ''
    const sniffing = !!item && extensionType(ext) === 'unknown'

    const media = useMediaUrl(item?.fullPath)
    const previewUrl = media.url ?? null
    const mimeType = useMimeType(media.url)

    const head = usePreviewBytes(sniffing ? previewUrl : null, { maxBytes: SNIFF_BYTES })
    const sniffed = head.buffer ? sniff(new Uint8Array(head.buffer)) : null
    const format = sniffing ? sniffed : ext
    const viewer = format === null ? null : viewerFor(format)
    const fileType = extensionType(format ?? '')
    const typeName = fileTypeName(fileType)
    const isTooLarge =
        !!viewer && isDocument(viewer) && item?.size !== undefined && item.size > DOCUMENT_MAX

    const [failedUrl, setFailedUrl] = useState<string | null>(null)

    const handleDownload = useCallback(() => {
        if (!item) return
        mediaUrl(item.fullPath, false)
            .then(openUrl)
            .catch((error: unknown) =>
                reportError(error, {
                    title: DOWNLOAD,
                    fallback: t`Could not get a download link for this file.`,
                    log: ['[preview] download link'],
                })
            )
    }, [item])

    const handleClose = useCallback(() => {
        setExpanded(false)
        onClose()
    }, [onClose])

    const renderPreview = () => {
        if (!item) {
            return (
                <div className="flex flex-col items-center justify-center h-full gap-3 text-sm text-default-500">
                    <PlainFileIcon className="size-12 text-default-300" />
                    <p>
                        <Trans>Select a file to preview</Trans>
                    </p>
                </div>
            )
        }

        const unsupportedFallback = (
            <PreviewNotice
                visual={<FileTile entry={item} type={fileType} />}
                title={t`Preview not available for this file type`}
                description={t`Download the file to access it locally.`}
                onDownload={handleDownload}
            />
        )

        if (sniffing) {
            const failure = media.error
                ? formatErrorMessage(media.error, t`The file could not be opened.`)
                : head.error
            if (failure) return <PreviewError message={failure} onDownload={handleDownload} />
            if (!head.buffer) return <PreviewLoading />
        }

        if (!viewer) {
            return unsupportedFallback
        }

        if (isTooLarge) {
            return (
                <PreviewNotice
                    visual={<FileTile entry={item} type={fileType} />}
                    title={t`File is too large to preview`}
                    description={tooLargeWords(item.size ?? 0)}
                    onDownload={handleDownload}
                />
            )
        }

        if (media.error) {
            return (
                <PreviewError
                    message={formatErrorMessage(media.error, t`The file could not be opened.`)}
                    onDownload={handleDownload}
                />
            )
        }

        if (isDocument(viewer)) {
            const DocumentViewer = DOCUMENT_VIEWERS[viewer]
            return <DocumentViewer url={previewUrl} name={item.name} onDownload={handleDownload} />
        }

        if (viewer === 'text') {
            return (
                <CodeMirrorPreview
                    url={previewUrl}
                    name={item.name}
                    decode={format === 'rtf' ? rtfToText : undefined}
                    onDownload={handleDownload}
                />
            )
        }

        if (viewer === 'embedded' || viewer === 'zip') {
            const ContainerViewer = viewer === 'zip' ? ZipPreview : EmbeddedPreview
            return (
                <ContainerViewer
                    url={previewUrl}
                    size={item.size}
                    name={item.name}
                    onDownload={handleDownload}
                    fallback={
                        <PreviewNotice
                            visual={<FileTile entry={item} type={fileType} />}
                            title={t`Preview not available`}
                            description={t`Download the file to access it locally.`}
                            onDownload={handleDownload}
                        />
                    }
                />
            )
        }

        if (!previewUrl) return <PreviewLoading />
        if (failedUrl === previewUrl) return <PreviewError onDownload={handleDownload} />
        const onMediaError = () => setFailedUrl(previewUrl)

        switch (viewer) {
            case 'image':
                return (
                    <div className="flex items-center justify-center w-full h-full p-4">
                        <img
                            src={previewUrl ?? undefined}
                            alt={item.name}
                            className="object-contain max-w-full max-h-full rounded-lg"
                            onError={onMediaError}
                        />
                    </div>
                )

            case 'video':
                return (
                    <div className="flex items-center justify-center w-full h-full p-4">
                        {/* biome-ignore lint/a11y/useMediaCaption: the user's own files have no captions to offer */}
                        <video
                            src={previewUrl ?? undefined}
                            controls={true}
                            className="max-w-full max-h-full rounded-lg"
                            autoPlay={false}
                            onError={onMediaError}
                        >
                            <Trans>This video can’t be played here.</Trans>
                        </video>
                    </div>
                )

            case 'audio':
                return (
                    <div className="flex flex-col items-center justify-center w-full h-full gap-4 p-6">
                        <FileTile entry={item} type={fileType} />
                        <p className="text-sm font-semibold text-center">{item.name}</p>
                        {/* biome-ignore lint/a11y/useMediaCaption: the user's own files have no captions to offer */}
                        <audio
                            src={previewUrl ?? undefined}
                            controls={true}
                            className="w-full max-w-md"
                            onError={onMediaError}
                        >
                            <Trans>This audio can’t be played here.</Trans>
                        </audio>
                    </div>
                )

            default: {
                const _exhaustive: never = viewer
                return _exhaustive
            }
        }
    }

    return (
        <ContentDrawer
            isOpen={!!item}
            placement={isRtl() ? 'left' : 'right'}
            size="md"
            onClose={handleClose}
            hideCloseButton={true}
            classNames={{
                base: cn(
                    'transition-[max-width] duration-300 ease-in-out',
                    expanded && 'max-w-[97vw]!'
                ),
            }}
        >
            <DrawerContent>
                <DrawerShellHeader
                    leading={
                        item && (
                            <span className="grid size-9 shrink-0 place-items-center rounded-[10px] bg-content1 shadow-[0_0_0_1px_rgb(0_0_0/0.08),0_1px_2px_rgb(0_0_0/0.08)] dark:bg-default-100 dark:shadow-[0_0_0_1px_rgb(255_255_255/0.08)]">
                                <FileIcon entry={item} type={fileType} size="md" />
                            </span>
                        )
                    }
                    title={item?.name ?? t({ message: 'Preview', context: 'heading' })}
                    description={
                        item && (
                            <span>
                                {typeName}
                                {item.size !== undefined && (
                                    <span className="normal-case tabular-nums">
                                        {' · '}
                                        {formatBytes(item.size, { maximumFractionDigits: 1 })}
                                    </span>
                                )}
                            </span>
                        )
                    }
                    actions={
                        item && (
                            <>
                                <Tooltip content={DOWNLOAD} {...TIP} closeDelay={0}>
                                    <Button
                                        isIconOnly={true}
                                        size="sm"
                                        variant="light"
                                        radius="full"
                                        aria-label={DOWNLOAD}
                                        onPress={handleDownload}
                                        className="text-default-500"
                                    >
                                        <DownloadBracketIcon className="size-4" />
                                    </Button>
                                </Tooltip>
                                <Tooltip
                                    content={expanded ? t`Collapse preview` : t`Expand preview`}
                                    {...TIP}
                                    closeDelay={0}
                                >
                                    <Button
                                        isIconOnly={true}
                                        size="sm"
                                        variant="light"
                                        radius="full"
                                        aria-label={
                                            expanded ? t`Collapse preview` : t`Expand preview`
                                        }
                                        onPress={() => setExpanded((value) => !value)}
                                        className="text-default-500"
                                    >
                                        {expanded ? (
                                            <CompressWideIcon className="size-4" />
                                        ) : (
                                            <ExpandWideIcon className="size-4" />
                                        )}
                                    </Button>
                                </Tooltip>
                            </>
                        )
                    }
                    onClose={handleClose}
                    closeLabel={t`Close preview`}
                    className="gap-2.5"
                />
                <DrawerBody className="p-0">
                    <div className="flex flex-col h-full">
                        <div className="relative flex-1 overflow-hidden">
                            <PreviewBoundary
                                resetKey={item?.fullPath ?? ''}
                                onDownload={handleDownload}
                            >
                                <Suspense fallback={<PreviewLoading />}>{renderPreview()}</Suspense>
                            </PreviewBoundary>
                        </div>

                        {item && (
                            <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-1.5 px-5 py-3.5 text-xs border-t shrink-0 border-divider bg-content1/70">
                                <dt className="text-default-500">
                                    {t({ message: 'Type', comment: 'Label: the type of a file.' })}
                                </dt>
                                <dd className="text-end [overflow-wrap:anywhere]">
                                    {mimeType ?? typeName}
                                </dd>
                                {item.size !== undefined && (
                                    <>
                                        <dt className="text-default-500">
                                            {t({
                                                message: 'Size',
                                                comment: 'The size of a file.',
                                            })}
                                        </dt>
                                        <dd className="text-end tabular-nums">
                                            {formatExactBytes(item.size)}
                                        </dd>
                                    </>
                                )}
                                {item.modTime && (
                                    <>
                                        <dt className="text-default-500">
                                            {t({
                                                message: 'Modified',
                                                comment: 'Label: when a file was last changed.',
                                            })}
                                        </dt>
                                        <dd className="text-end tabular-nums">
                                            {Number.isNaN(Date.parse(item.modTime))
                                                ? item.modTime
                                                : formatDate(item.modTime)}
                                        </dd>
                                    </>
                                )}
                                <dt className="text-default-500">
                                    {t({ message: 'Location', comment: 'Label: where a file is.' })}
                                </dt>
                                <dd
                                    className="text-end truncate ltr-text rtl:text-left!"
                                    title={item.fullPath}
                                >
                                    {item.remote === 'UI_LOCAL_FS'
                                        ? t({
                                              message: 'Local',
                                              comment: 'Where a file is: on this computer.',
                                          })
                                        : item.remote}
                                </dd>
                            </dl>
                        )}
                    </div>
                </DrawerBody>
            </DrawerContent>
        </ContentDrawer>
    )
}
