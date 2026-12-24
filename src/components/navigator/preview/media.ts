import { useQuery } from '@tanstack/react-query'
import { media as api } from '../../../../lib/core/api'
import { coreKey } from '../../../../lib/core/query'
import type { Media } from '../../../../lib/core/types'
import { platform } from '../../../../lib/shell'

// The MIME types that WebKitGTK's canPlayType knows. It knows ASF only as video/x-ms-asf.
const WEBKITGTK_TYPES = new Map([
    ['mp4', 'video/mp4'],
    ['m4v', 'video/x-m4v'],
    ['mov', 'video/quicktime'],
    ['3gp', 'video/3gpp'],
    ['webm', 'video/webm'],
    ['mkv', 'video/x-matroska'],
    ['avi', 'video/x-msvideo'],
    ['wmv', 'video/x-ms-asf'],
    ['flv', 'video/x-flv'],
    ['mpg', 'video/mpeg'],
    ['mpeg', 'video/mpeg'],
    ['ogv', 'video/ogg'],
    ['mp3', 'audio/mpeg'],
    ['wav', 'audio/wav'],
    ['ogg', 'audio/ogg'],
    ['opus', 'audio/opus'],
    ['flac', 'audio/flac'],
    ['aac', 'audio/aac'],
    ['m4a', 'audio/mp4'],
    ['wma', 'video/x-ms-asf'],
    ['aiff', 'audio/x-aiff'],
    ['mid', 'audio/midi'],
    ['midi', 'audio/midi'],
])

/**
 * WebKitGTK's page process can crash when GStreamer lacks plugins (#282). Elsewhere, canPlayType
 * rejects files that the webview plays, such as .mov in WebView2.
 */
export function canPlayHere(extension: string): boolean {
    if (platform() !== 'linux') return true
    const type = WEBKITGTK_TYPES.get(extension.toLowerCase())
    return type !== undefined && document.createElement('video').canPlayType(type) !== ''
}

export async function mediaUrl(path: string, inline: boolean): Promise<string> {
    const signed = await api.SignURL(path, inline)
    return signed.url
}

/** `'static'` is the staleTime that invalidating every query leaves alone. */
export function keepWhileFresh(query: {
    state: { data?: Media.SignedURL; dataUpdatedAt: number }
}): 'static' | 0 {
    const { data, dataUpdatedAt: signedAt } = query.state
    if (!data?.expiresAt) return 0
    return Date.now() < signedAt + (data.expiresAt - signedAt) / 2 ? 'static' : 0
}

export function mediaQuery(path: string | undefined, inline: boolean) {
    return {
        queryKey: coreKey('media', 'SignURL', { path: path ?? '', inline }),
        queryFn: () => api.SignURL(path ?? '', inline),
        enabled: !!path,
        staleTime: keepWhileFresh,
        refetchOnWindowFocus: false,
        refetchOnReconnect: false,
    }
}

export interface MediaUrl {
    url: string | undefined
    error: Error | null
}

export function useMediaUrl(path: string | undefined, inline = true): MediaUrl {
    const { data, error } = useQuery(mediaQuery(path, inline))
    return { url: data?.url, error: error ?? null }
}

/** The MIME type that rclone gives the file at a media URL, without parameters such as the charset. */
export function useMimeType(url: string | undefined): string | undefined {
    const { data } = useQuery({
        queryKey: ['media', 'mimeType', url],
        queryFn: async () => {
            const response = await fetch(url ?? '', { method: 'HEAD' })
            if (!response.ok) throw new Error(`HTTP ${response.status}`)
            return response.headers.get('Content-Type')?.split(';')[0].trim() || null
        },
        enabled: !!url,
        retry: false,
        refetchOnWindowFocus: false,
        refetchOnReconnect: false,
    })
    return data ?? undefined
}
