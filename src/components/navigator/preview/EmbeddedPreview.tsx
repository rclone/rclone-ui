import { lazy, type ReactNode, useEffect, useState } from 'react'
import { PreviewError, PreviewLoading, type PreviewViewerProps } from './previewStates'
import { rangeReader, readZipEntry } from './zip'

const PdfPreview = lazy(() => import('./PdfPreview'))

// iWork 2013 and later keep preview.jpg, iWork '09 keeps the QuickLook files, and ODF keeps a
// thumbnail.
const PREVIEWS = [
    'preview.jpg',
    'QuickLook/Preview.pdf',
    'QuickLook/Thumbnail.jpg',
    'Thumbnails/thumbnail.png',
]

type Found =
    | { kind: 'reading' }
    | { kind: 'none' }
    | { kind: 'failed'; message: string }
    | { kind: 'image' | 'pdf'; url: string }

const READING: Found = { kind: 'reading' }

function useEmbeddedPreview(url: string | null, size: number | undefined): Found {
    const [state, setState] = useState<{ url: string | null; found: Found }>({
        url: null,
        found: READING,
    })

    useEffect(() => {
        if (url === null || size === undefined) return
        const abortController = new AbortController()
        let objectUrl: string | null = null

        readZipEntry(rangeReader(url, abortController.signal), size, PREVIEWS).then(
            (entry) => {
                if (abortController.signal.aborted) return
                if (!entry) {
                    setState({ url, found: { kind: 'none' } })
                    return
                }
                objectUrl = URL.createObjectURL(new Blob([entry.data]))
                const kind = entry.name.endsWith('.pdf') ? 'pdf' : 'image'
                setState({ url, found: { kind, url: objectUrl } })
            },
            (error: unknown) => {
                if (abortController.signal.aborted) return
                const message = error instanceof Error ? error.message : String(error)
                setState({ url, found: { kind: 'failed', message } })
            }
        )

        return () => {
            abortController.abort()
            if (objectUrl) URL.revokeObjectURL(objectUrl)
        }
    }, [url, size])

    if (size === undefined) return { kind: 'none' }
    return state.url === url ? state.found : READING
}

/** Shows the preview image or PDF that iWork and OpenDocument files carry inside them. */
export default function EmbeddedPreview({
    url,
    size,
    name,
    onDownload,
    fallback,
}: PreviewViewerProps & { size: number | undefined; fallback: ReactNode }) {
    const found = useEmbeddedPreview(url, size)
    const [brokenUrl, setBrokenUrl] = useState<string | null>(null)

    switch (found.kind) {
        case 'reading':
            return <PreviewLoading />
        case 'none':
            return fallback
        case 'failed':
            return <PreviewError message={found.message} onDownload={onDownload} />
        case 'pdf':
            return <PdfPreview url={found.url} name={name} onDownload={onDownload} />
        case 'image':
            if (brokenUrl === found.url) return <PreviewError onDownload={onDownload} />
            return (
                <div className="flex items-center justify-center w-full h-full p-4">
                    <img
                        src={found.url}
                        alt={name}
                        className="object-contain max-w-full max-h-full rounded-lg bg-white"
                        onError={() => setBrokenUrl(found.url)}
                    />
                </div>
            )
        default: {
            const _exhaustive: never = found
            return _exhaustive
        }
    }
}
