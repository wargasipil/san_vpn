// The big round toggle: filled in the brand colour while a network is up
// here, outlined while off, with a spinning ring while it is on its way. Its
// glyph is larger than the kit's icon sizes on purpose: it is the screen's
// one main control, as on Android.
import { Box, chakra, Icon, Spinner } from '@chakra-ui/react'
import { PowerIcon } from 'lucide-react'

export interface PowerButtonProps {
  on: boolean
  working: boolean
  disabled: boolean
  busy: boolean
  label: string
  onClick(): void
}

export function PowerButton({ on, working, disabled, busy, label, onClick }: PowerButtonProps) {
  return (
    <Box position="relative" boxSize="168px" mx="auto" display="grid" placeItems="center">
      {working && (
        <Spinner
          position="absolute"
          inset="0"
          boxSize="168px"
          borderWidth="3px"
          color="brand.solid"
          css={{ '--spinner-track-color': 'colors.brand.muted' }}
          animationDuration="1.2s"
        />
      )}
      <chakra.button
        type="button"
        aria-label={label}
        aria-pressed={on}
        aria-busy={busy || undefined}
        disabled={disabled || busy}
        onClick={onClick}
        boxSize="150px"
        rounded="full"
        display="grid"
        placeItems="center"
        cursor="pointer"
        borderWidth="2px"
        bg={on ? 'brand.solid' : 'surface'}
        color={on ? 'brand.contrast' : 'brand.fg'}
        borderColor={on ? 'brand.solid' : 'border'}
        boxShadow={on ? '0 0 0 8px {colors.brand.muted}' : 'none'}
        transition="background 0.2s, box-shadow 0.2s"
        _hover={{ borderColor: 'brand.solid' }}
        _focusVisible={{ outline: '2px solid', outlineColor: 'brand.focusRing', outlineOffset: '6px' }}
        _disabled={{ cursor: 'not-allowed', opacity: 0.5, _hover: { borderColor: on ? 'brand.solid' : 'border' } }}
      >
        <Icon boxSize="14" asChild>
          <PowerIcon />
        </Icon>
      </chakra.button>
    </Box>
  )
}
