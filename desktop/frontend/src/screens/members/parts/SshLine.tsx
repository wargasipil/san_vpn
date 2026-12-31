// The line to log in to the picked member, ready to copy, and the SSH user
// it uses.
import { Field, Input, Stack } from '@chakra-ui/react'
import { CodeBlock } from '@wargasipil/san-ui-kit'
import { sshLine } from '../../../format'
import { useText } from '../../../i18n/useText'

export interface SshLineProps {
  address: string
  user: string
  onUserChange(user: string): void
}

export function SshLine({ address, user, onUserChange }: SshLineProps) {
  const { t } = useText()
  return (
    <Stack gap="3">
      <CodeBlock code={sshLine(user, address)} title={t('members.ssh')} size="sm" data-testid="ssh-line" />
      <Field.Root>
        <Field.Label>{t('members.sshUser')}</Field.Label>
        <Input
          value={user}
          onChange={(e) => onUserChange(e.target.value)}
          placeholder={t('members.sshUserPlaceholder')}
          bg="surface"
          spellCheck={false}
          autoComplete="off"
        />
        <Field.HelperText>{t('members.sshHelp')}</Field.HelperText>
      </Field.Root>
    </Stack>
  )
}
