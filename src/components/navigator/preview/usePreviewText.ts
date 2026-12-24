import { useMemo } from 'react'
import usePreviewBytes from './usePreviewBytes'

const decoder = new TextDecoder('utf-8')

const utf8 = (bytes: Uint8Array) => decoder.decode(bytes)

export default function usePreviewText(
    url: string | null,
    { maxBytes, decode = utf8 }: { maxBytes?: number; decode?: (bytes: Uint8Array) => string } = {}
) {
    const { buffer, isLoading, error, progress, truncated } = usePreviewBytes(url, { maxBytes })
    const text = useMemo(() => {
        if (!buffer) return null
        const decoded = decode(new Uint8Array(buffer))
        if (!truncated) return decoded
        const end = decoded.lastIndexOf('\n')
        return end === -1 ? decoded : decoded.slice(0, end + 1)
    }, [buffer, truncated, decode])
    return { text, isLoading, error, progress, truncated }
}
