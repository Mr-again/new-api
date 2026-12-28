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
import { render, screen, waitFor, fireEvent } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { it, expect, vi } from 'vitest'

import { api } from '@/lib/api'

import { PriceBooks } from '../price-books'

it('copies expressions independently and saves all books with the original version', async () => {
  const user = userEvent.setup()
  const standard = { example: 'tier("base", p * 2 + c * 4)' }
  const config = {
    enabled: true,
    books: { Standard: standard },
    bindings: { default: 'Standard' },
    aliases: {},
  }
  const data = {
    version: 'one',
    config,
    expressions: standard,
    groups: { default: 1 },
  }
  const response = { data: { success: true, data }, status: 200 }
  vi.spyOn(api, 'get').mockResolvedValue(response)
  const save = vi.spyOn(api, 'patch').mockResolvedValue(response)
  const client = new QueryClient()
  render(
    <QueryClientProvider client={client}>
      <PriceBooks />
    </QueryClientProvider>
  )
  await user.type(await screen.findByPlaceholderText('New price book'), 'VIP')
  await user.click(screen.getByText('Copy current book'))
  expect(screen.getByLabelText('Price books')).toHaveValue('VIP')
  fireEvent.change(screen.getByLabelText('Price books'), {
    target: { value: 'Standard' },
  })
  await user.click(screen.getByText('Save changes'))
  await user.click(await screen.findByText('Continue'))
  await waitFor(() =>
    expect(save).toHaveBeenCalledWith('/api/option/model_pricing?books=true', {
      version: 'one',
      config: { ...config, books: { Standard: standard, VIP: standard } },
    })
  )
  vi.restoreAllMocks()
})
