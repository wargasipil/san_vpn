// renderApp shows the whole app on a fake backend, as the window does.
import { render } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import App from '../App'
import { createFakeApi, type FakeOptions } from '../api/fake'

export function renderApp(options: FakeOptions = {}) {
  const api = createFakeApi(options)
  const user = userEvent.setup()
  const view = render(<App api={api} />)
  return { api, user, ...view }
}

// callsOf lists the arguments of every call of one method.
export function callsOf(api: ReturnType<typeof createFakeApi>, name: string): unknown[][] {
  return api.calls.filter(([n]) => n === name).map(([, ...args]) => args)
}
