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
import { useTranslation } from 'react-i18next'

import {
  formatPricingAmount,
  getSitePricingCurrency,
  isValidPricingCurrency,
  USD_PRICING_CURRENCY,
} from '@/features/model-pricing/currency'
import {
  parseTiersFromExpr,
  splitBillingExprAndRequestRules,
} from '@/features/pricing/lib/billing-expr'
import { useSystemConfigStore } from '@/stores/system-config-store'

export function BookRates({
  rates,
  target,
}: {
  rates: Record<string, string>
  target?: string
}) {
  const { t } = useTranslation()
  const site = getSitePricingCurrency(
    useSystemConfigStore((s) => s.config.currency)
  )
  const currency = isValidPricingCurrency(site) ? site : USD_PRICING_CURRENCY
  return (
    <span className='grid w-full min-w-0 grid-cols-[minmax(0,1fr)_auto_auto] items-baseline gap-x-3 gap-y-1 text-xs tabular-nums'>
      {target && (
        <span
          className='text-primary col-span-3 truncate font-mono'
          title={target}
        >
          → {target}
        </span>
      )}
      <span className='text-muted-foreground'>{currency.label} / 1M</span>
      <span className='text-muted-foreground text-right'>{t('Input')}</span>
      <span className='text-muted-foreground text-right'>{t('Output')}</span>
      {Object.entries(rates).map(([name, expr]) => {
        const tier = parseTiersFromExpr(
          splitBillingExprAndRequestRules(expr).billingExpr
        )[0]
        return (
          <span key={name} className='contents'>
            <span className='truncate' title={name}>
              {name}
            </span>
            {typeof tier?.inputPrice === 'number' &&
            typeof tier.outputPrice === 'number' ? (
              <>
                <span className='text-right font-medium'>
                  {formatPricingAmount(tier.inputPrice, currency)}
                </span>
                <span className='text-right font-medium'>
                  {formatPricingAmount(tier.outputPrice, currency)}
                </span>
              </>
            ) : (
              <span className='col-span-2 text-right'>
                {t('Tiered pricing')}
              </span>
            )}
          </span>
        )
      })}
    </span>
  )
}
