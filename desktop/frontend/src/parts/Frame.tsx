// The window's frame: a header on top, the page scrolling under it, and an
// optional bar at the bottom.
//
// Not the kit's AppShell: at 480 px AppShell shows its phone layout, whose
// bottom bar holds exactly three items (the page, the menu, the account) and
// whose pages live in a menu drawer. This app has three screens and no
// account, so a compact header (the network picker) over a three-tab bottom
// bar, as the Android app has, fits the window better.
import { Box, Flex, type BoxProps, type FlexProps } from '@chakra-ui/react'
import type { ReactNode } from 'react'

// frameProps lay out the whole window; Shell puts them on its Tabs.Root.
export const frameProps = {
  display: 'flex',
  flexDirection: 'column',
  h: '100dvh',
  bg: 'page',
} as const satisfies FlexProps

export function Frame({ children }: { children: ReactNode }) {
  return <Flex {...frameProps}>{children}</Flex>
}

// Page is the scrolling content area, a reading width wide. Its props go on
// the scrolling box (Shell's tab panels pass their own).
export function Page({ children, ...rest }: BoxProps) {
  return (
    <Box flex="1" minH="0" overflowY="auto" {...rest}>
      <Box maxW="xl" mx="auto" px="4" pt="5" pb="6">
        {children}
      </Box>
    </Box>
  )
}
