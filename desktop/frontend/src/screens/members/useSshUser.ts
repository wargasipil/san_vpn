// The SSH user of the Members screen's ssh line. It is this window's own
// preference, so it lives in localStorage, as the Android app keeps it in
// its settings.
import { useState } from 'react'

export const sshUserKey = 'san-vpn-ssh-user'

function read(): string {
  try {
    return localStorage.getItem(sshUserKey) ?? ''
  } catch {
    return ''
  }
}

export function useSshUser(): [string, (user: string) => void] {
  const [user, setUser] = useState(read)
  const save = (next: string) => {
    setUser(next)
    try {
      localStorage.setItem(sshUserKey, next.trim())
    } catch {
      // storage off: the user stays for this session
    }
  }
  return [user, save]
}
