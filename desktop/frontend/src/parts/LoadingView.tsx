// The window while the first load runs: the header at once, and a skeleton
// of the Connect screen after 0.3 s (the kit's loading rules). A failed load
// leaves it empty; its toast offers Try again.
import { Heading, Stack } from '@chakra-ui/react'
import { LoadingArea, SanSkeleton, useLoadingState } from '@wargasipil/san-ui-kit'
import { useText } from '../i18n/useText'
import { AppHeader } from './AppHeader'
import { Frame, Page } from './Frame'

export function LoadingView({ loading }: { loading: boolean }) {
  const { t } = useText()
  const view = useLoadingState(loading)
  return (
    <Frame>
      <AppHeader>
        <Heading as="h1" textStyle="lg" fontWeight="bold">
          {t('app.name')}
        </Heading>
      </AppHeader>
      <Page>
        {view.show && (
          <LoadingArea slow={view.slow}>
            <Stack gap="4" align="center">
              <SanSkeleton shape="circle" boxSize="150px" />
              <SanSkeleton w="40%" />
              <SanSkeleton shape="block" h="40" w="full" />
            </Stack>
          </LoadingArea>
        )}
      </Page>
    </Frame>
  )
}
