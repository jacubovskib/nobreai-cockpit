import type { ReactNode } from 'react'

// Ícones do time em SVG inline (traço, 24×24). São decorativos: o nome acessível
// vem do texto ou do aria-label de quem os usa.
export interface IconProps { size?: number; className?: string }

function svg(d: ReactNode, strokeWidth = 1.9) {
  return function Icon({ size = 16, className }: IconProps) {
    return (
      <svg aria-hidden="true" focusable="false" className={className} width={size} height={size} viewBox="0 0 24 24" fill="none"
        stroke="currentColor" strokeWidth={strokeWidth} strokeLinecap="round" strokeLinejoin="round">
        {d}
      </svg>
    )
  }
}

export const IconSprint = svg(<><rect x="3" y="4" width="18" height="16" rx="2" /><path d="M9 4v16M15 4v16" /></>)
export const IconBacklog = svg(<path d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01" />)
export const IconAssistant = svg(<><path d="M12 3l1.9 5.3L19 10l-5.1 1.7L12 17l-1.9-5.3L5 10l5.1-1.7L12 3z" /><path d="M19 15l.9 2.1L22 18l-2.1.9L19 21l-.9-2.1L16 18l2.1-.9L19 15z" /></>)
export const IconAgents = svg(<><rect x="3" y="4" width="18" height="12" rx="2" /><path d="M7 20h10M9 16v4M15 16v4" /><path d="m9 10 2 2 4-4" /></>)
export const IconTeam = svg(<><path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" /><circle cx="9" cy="7" r="4" /><path d="M22 21v-2a4 4 0 0 0-3-3.87M16 3.13a4 4 0 0 1 0 7.75" /></>)
export const IconPulse = svg(<path d="M22 12h-4l-3 9L9 3l-3 9H2" />)
export const IconSearch = svg(<><circle cx="11" cy="11" r="7" /><path d="m20 20-3.5-3.5" /></>, 2)
export const IconBell = svg(<><path d="M18 8A6 6 0 0 0 6 8c0 7-3 9-3 9h18s-3-2-3-9" /><path d="M13.73 21a2 2 0 0 1-3.46 0" /></>, 2)
export const IconSun = svg(<><circle cx="12" cy="12" r="4" /><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41" /></>, 2)
export const IconMoon = svg(<path d="M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8z" />, 2)
export const IconPlus = svg(<path d="M12 5v14M5 12h14" />, 2.4)
export const IconMenu = svg(<path d="M4 7h16M4 12h16M4 17h16" />, 2)
export const IconClose = svg(<path d="M18 6 6 18M6 6l12 12" />, 2)
export const IconLogout = svg(<><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" /><path d="m16 17 5-5-5-5M21 12H9" /></>, 2)
export const IconCheck = svg(<path d="m5 12 5 5L20 7" />, 2.2)
export const IconChevronRight = svg(<path d="m9 6 6 6-6 6" />, 2)
export const IconChevronDown = svg(<path d="m6 9 6 6 6-6" />, 2)
export const IconExternal = svg(<><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6" /><path d="M15 3h6v6M10 14 21 3" /></>, 2)
export const IconExpand = svg(<path d="M15 3h6v6M9 21H3v-6M21 3l-7 7M3 21l7-7" />, 2)
export const IconAlert = svg(<><path d="M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z" /><path d="M12 9v4M12 17h.01" /></>, 2)
export const IconQuestion = svg(<><circle cx="12" cy="12" r="10" /><path d="M9.1 9a3 3 0 0 1 5.8 1c0 2-3 3-3 3M12 17h.01" /></>, 2)
export const IconCard = svg(<><rect x="3" y="5" width="18" height="14" rx="2" /><path d="M7 10h10M7 14h6" /></>)
export const IconStory = svg(<><path d="M6 3h12a1 1 0 0 1 1 1v17l-7-4-7 4V4a1 1 0 0 1 1-1z" /></>)
export const IconClock = svg(<><circle cx="12" cy="12" r="9" /><path d="M12 7v5l3 2" /></>, 2)
export const IconList = svg(<path d="M4 6h16M4 12h16M4 18h16" />, 2)
export const IconColumns = svg(<><rect x="3" y="4" width="18" height="16" rx="2" /><path d="M12 4v16" /></>)
export const IconFilter = svg(<path d="M3 5h18l-7 8v6l-4-2v-4L3 5z" />)
export const IconDevice = svg(<><rect x="2" y="4" width="20" height="13" rx="2" /><path d="M8 21h8M12 17v4" /></>)
export const IconCopy = svg(<><rect x="9" y="9" width="12" height="12" rx="2" /><path d="M5 15V5a2 2 0 0 1 2-2h10" /></>, 2)
export const IconSend = svg(<path d="M22 2 11 13M22 2l-7 20-4-9-9-4 20-7z" />, 2)
export const IconCoin = svg(<><circle cx="12" cy="12" r="9" /><path d="M15 9.5C14.5 8.5 13.4 8 12 8c-1.7 0-3 .8-3 2s1.3 1.7 3 2 3 .8 3 2-1.3 2-3 2c-1.4 0-2.5-.5-3-1.5M12 6v2M12 16v2" /></>)
