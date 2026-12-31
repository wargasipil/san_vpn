// The top bar of every screen: the mark (or a back button), the title or the
// network picker, and the language and colour mode switches.
import { Flex, HStack } from '@chakra-ui/react'
import { LanguageSwitch, ThemeSwitch } from '@wargasipil/san-ui-kit'
import type { ReactNode } from 'react'
import { AppMark } from './AppMark'

export function AppHeader({ start, children }: { start?: ReactNode; children: ReactNode }) {
  return (
    <Flex as="header" flexShrink={0} align="center" gap="3" h="14" px="4" bg="surface" borderBottomWidth="1px" borderColor="border">
      {start ?? <AppMark />}
      <Flex flex="1" minW="0" align="center">
        {children}
      </Flex>
      <HStack gap="1" flexShrink={0}>
        <LanguageSwitch />
        <ThemeSwitch />
      </HStack>
    </Flex>
  )
}
