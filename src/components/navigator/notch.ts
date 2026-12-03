/**
 * On macOS 26, the window's zoom button covers the top left corner of the panel that has its
 * sidebar on the left. That corner gets a round notch around the button, with rounded joins to
 * the panel's top and left edges. AppKit draws the macOS 26 buttons only in an app built with the
 * macOS 26 SDK or later. FilePanel fills the window from its top left corner.
 */

// The zoom button's centre and radius in the window, from AppKit's frame of the button.
const BUTTON = { x: 62, y: 16, radius: 7 }
// The panel's top left corner in the window: FilePanel's padding, the sidebar and the gap.
const PANEL = { x: 64, y: 8 }
const SPACE = 6
const ROUNDING = 6
// The panel's shadow is outside its box, so the clip goes past the box. FAR is past the right
// and bottom edges of any panel.
const SHADOW = 40
const FAR = 100000

type Point = { x: number; y: number }

const center = { x: BUTTON.x - PANEL.x, y: BUTTON.y - PANEL.y }
const radius = BUTTON.radius + SPACE
const reach = radius + ROUNDING
// The centres of the two roundings. Each rounding touches the notch and one edge.
const topRounding = {
    x: center.x + Math.sqrt(reach ** 2 - (ROUNDING - center.y) ** 2),
    y: ROUNDING,
}
const leftRounding = {
    x: ROUNDING,
    y: center.y + Math.sqrt(reach ** 2 - (ROUNDING - center.x) ** 2),
}

function round(n: number): number {
    return Math.round(n * 100) / 100
}

/** The point at a distance from the notch's centre, on the line to a rounding's centre. */
function toward(rounding: Point, distance: number): string {
    const x = center.x + ((rounding.x - center.x) * distance) / reach
    const y = center.y + ((rounding.y - center.y) * distance) / reach
    return `${round(x)} ${round(y)}`
}

const top = round(topRounding.x)
const left = round(leftRounding.y)

// The paths are in px from the panel's top left corner.
export const NOTCH = {
    corner: { left: PANEL.x, top: PANEL.y },
    clip: [
        `path('M ${top} ${-SHADOW} H ${FAR} V ${FAR} H ${-SHADOW} V ${left} H 0`,
        `A ${ROUNDING} ${ROUNDING} 0 0 1 ${toward(leftRounding, radius)}`,
        `A ${radius} ${radius} 0 0 0 ${toward(topRounding, radius)}`,
        `A ${ROUNDING} ${ROUNDING} 0 0 1 ${top} 0 Z')`,
    ].join(' '),
    // The panel's ring is 1px outside its edge, so this line runs 0.5px inside the notch.
    ring: [
        `M ${top} -0.5`,
        `A ${ROUNDING + 0.5} ${ROUNDING + 0.5} 0 0 0 ${toward(topRounding, radius - 0.5)}`,
        `A ${radius - 0.5} ${radius - 0.5} 0 0 1 ${toward(leftRounding, radius - 0.5)}`,
        `A ${ROUNDING + 0.5} ${ROUNDING + 0.5} 0 0 0 -0.5 ${left}`,
    ].join(' '),
}
