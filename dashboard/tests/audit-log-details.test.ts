import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

const css = readFileSync(new URL('../src/pages/audit-log.css', import.meta.url), 'utf8').replace(/\/\*[\s\S]*?\*\//g, '')
const rules = [...css.matchAll(/([^{}]+)\{([^}]*)\}/g)].map(([, selectors, body]) => ({ selectors: selectors.split(',').map((s) => s.trim()), body }))
const declarationsFor = (selector: string) => rules.filter((rule) => rule.selectors.includes(selector)).map((rule) => rule.body).join(';')

test('the Details column wraps long text instead of truncating it', () => {
  const details = declarationsFor('.audit-log-table td:nth-child(4)')
  assert.match(details, /white-space:\s*normal/)
  assert.match(details, /overflow-wrap:\s*anywhere/)
  for (const selector of rules.flatMap((rule) => rule.body.includes('ellipsis') ? rule.selectors : [])) {
    assert.ok(!/nth-child\((n\+[234]|4)\)/.test(selector), `${selector} must not truncate the Details column`)
  }
})

test('Actor and Action keep one line with an ellipsis', () => {
  for (const column of [2, 3]) assert.match(declarationsFor(`.audit-log-table td:nth-child(${column})`), /text-overflow:\s*ellipsis/)
})
