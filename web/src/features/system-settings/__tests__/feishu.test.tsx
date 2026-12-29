/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup,render,screen,waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach,expect,test,vi } from 'vitest'
import { api } from '@/lib/api'
import { FeishuSettings } from '../feishu'

vi.mock('@/lib/api',()=>({api:{get:vi.fn(),put:vi.fn(),post:vi.fn()}}))
vi.mock('../components/settings-page',()=>({SettingsPageFrame:({children}:{children: React.ReactNode})=>children}))
afterEach(cleanup)

test('saves a release alert before allowing a test and clears sensitive inputs',async()=>{
const config={enabled:false,configured:false,signed:false,version:'v1.0.0-rc.53-527c7223d',baseline:'v1.0.0-rc.53',state:{}}
vi.mocked(api.get).mockResolvedValue({data:{success:true,data:config}})
vi.mocked(api.put).mockResolvedValue({data:{success:true,data:{...config,enabled:true,configured:true,signed:true}}})
vi.mocked(api.post).mockResolvedValue({data:{success:true}})
const user=userEvent.setup()
render(<QueryClientProvider client={new QueryClient()}><FeishuSettings/></QueryClientProvider>)
await screen.findByText(config.baseline)
const send=screen.getByRole('button',{name:'Send test notification'})
expect(send).toBeDisabled()
await user.click(screen.getByRole('switch'))
const hook=screen.getByLabelText('Webhook URL')
const secret=screen.getByLabelText('Signing secret (optional)')
const url='https://open.feishu.cn/open-apis/bot/v2/hook/test-only'
await user.type(hook,url)
await user.type(secret,'example')
await user.click(screen.getByRole('button',{name:'Save changes'}))
await waitFor(()=>expect(send).toBeEnabled())
expect(api.put).toHaveBeenCalledWith('/api/option/feishu',{enabled:true,webhook:url,secret:'example',clear_secret:false})
expect(hook).toHaveValue('')
expect(secret).toHaveValue('')
await user.click(send)
await waitFor(()=>expect(api.post).toHaveBeenCalledWith('/api/option/feishu/test'))
})
