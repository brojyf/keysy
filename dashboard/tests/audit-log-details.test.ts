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
  for (const column of [2, 3]) {
    const cell = declarationsFor(`.audit-log-table td:nth-child(${column})`)
    assert.match(cell, /white-space:\s*nowrap/)
    assert.match(cell, /text-overflow:\s*ellipsis/)
  }
})

test('event cells align to the top, and the empty and error cell stays centered', () => {
  assert.match(declarationsFor('.audit-log-table td:not(.account-table-empty)'), /vertical-align:\s*top/)
  assert.doesNotMatch(declarationsFor('.audit-log-table td'), /vertical-align/)
})
