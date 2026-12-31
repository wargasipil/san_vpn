// useText is the kit's useT, typed with the app's keys.
import { useT } from '@wargasipil/san-ui-kit'
import type { AppKey } from './messages'

export const useText = () => useT<AppKey>()
