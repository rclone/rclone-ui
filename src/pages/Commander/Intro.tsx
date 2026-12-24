import { Tooltip } from '@heroui/react'
import { t } from '@lingui/core/macro'
import { InfoCircle as InfoCircleIcon } from '@zappicon/react'
import { lazy, Suspense, useEffect, useState } from 'react'
import { usePref, usePrefsLoaded } from '../../../lib/prefs'
import { TIP } from '../../components/look/tip'

const SEEN = 'commanderIntro'
const IntroDialog = lazy(() => import('./IntroDialog'))

/** Shows the intro the first time the Commander opens, and again each time `replays` goes up. */
export default function Intro({ replays }: { replays: number }) {
    const loaded = usePrefsLoaded()
    const [acknowledged, setAcknowledged] = usePref('acknowledgements')
    const [due, setDue] = useState<boolean | null>(null)
    useEffect(() => {
        if (loaded && due === null) setDue(!acknowledged.includes(SEEN))
    }, [loaded, due, acknowledged])

    if (!due && replays === 0) return null
    const close = () => {
        if (acknowledged.includes(SEEN)) return
        setAcknowledged([...acknowledged, SEEN]).catch((error: unknown) =>
            console.warn('could not save the Commander intro as seen', error)
        )
    }
    return (
        <Suspense fallback={null}>
            <IntroDialog key={replays} onClose={close} />
        </Suspense>
    )
}

export function IntroButton({ onPress }: { onPress: () => void }) {
    const label = t({
        message: 'Show the tour',
        comment: 'Button: shows again the steps that explain the Commander when it first opens.',
    })
    return (
        <Tooltip content={label} placement="left" {...TIP} closeDelay={0} delay={250}>
            <button
                type="button"
                aria-label={label}
                onClick={onPress}
                className="grid size-7 shrink-0 place-items-center rounded-lg text-default-500 outline-none transition-colors duration-150 hover:bg-black/5 hover:text-foreground focus-visible:ring-2 focus-visible:ring-primary dark:hover:bg-white/8"
            >
                <InfoCircleIcon className="size-4" />
            </button>
        </Tooltip>
    )
}
