// The app's mark: a white shield on a dark rounded square, as on Android.
import { Box } from '@chakra-ui/react'
import { SanIcon } from '@wargasipil/san-ui-kit'
import { ShieldCheckIcon } from 'lucide-react'

export function AppMark() {
  return (
    <Box
      aria-hidden="true"
      flexShrink={0}
      boxSize="8"
      rounded="lg"
      bg="gray.900"
      color="white"
      display="grid"
      placeItems="center"
      _dark={{ bg: 'gray.700' }}
    >
      <SanIcon icon={ShieldCheckIcon} size="md" />
    </Box>
  )
}
