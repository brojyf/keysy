import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

const contentWidth = 'var(--content-width)'
// Loading skeletons that include the 32px page padding on both sides.
const paddedContentWidth = 'calc(var(--content-width) + 64px)'

function maxWidthOf(cssPath: string, selector: string) {
  const css = readFileSync(new URL(cssPath, import.meta.url), 'utf8')
  const rule = css.match(new RegExp(`(?:^|\\n)${selector.replace('.', '\\.')} \\{([^}]*)\\}`))
  assert.ok(rule, `${selector} rule exists`)
  return rule[1].match(/max-width:\s*([^;]+);/)?.[1].trim()
}

// Account, People, and Settings content is 700px wide, so it fits beside the Agent panel in a 1440px window.
test('Account, People, and Settings content is 700px wide', () => {
  const globals = readFileSync(new URL('../src/app/globals.css', import.meta.url), 'utf8')
  assert.equal(globals.match(/--content-width:\s*([^;]+);/)?.[1].trim(), '700px')
})

test('content and loading skeletons share one content width', () => {
  for (const selector of ['.account-sections', '.account-table', '.account-toolbar', '.account-organizations-empty']) {
    assert.equal(maxWidthOf('../src/components/account.css', selector), contentWidth, selector)
  }
  const skeleton = '../src/components/loading-skeleton.css'
  assert.equal(maxWidthOf(skeleton, '.skeleton-member-table'), contentWidth)
  assert.equal(maxWidthOf(skeleton, '.skeleton-sessions'), contentWidth)
  assert.equal(maxWidthOf(skeleton, '.skeleton-form'), paddedContentWidth)
  assert.equal(maxWidthOf(skeleton, '.skeleton-account-table'), paddedContentWidth)
})

// Figma Audit log: the table keeps its Agent-open width (940px in a 1440px window) when the Agent panel is closed.
test('the audit log table, pagination, and skeleton share one 940px max width', () => {
  const globals = readFileSync(new URL('../src/app/globals.css', import.meta.url), 'utf8')
  assert.equal(globals.match(/--audit-log-width:\s*([^;]+);/)?.[1].trim(), '940px')
  const auditLogWidth = 'var(--audit-log-width)'
  assert.equal(maxWidthOf('../src/pages/audit-log.css', '.audit-log-table'), auditLogWidth)
  assert.equal(maxWidthOf('../src/pages/audit-log.css', '.audit-log-pagination'), auditLogWidth)
  assert.equal(maxWidthOf('../src/components/loading-skeleton.css', '.skeleton-audit-table'), auditLogWidth)
})

// The search box ends where the Details column starts (122 + 212 + 209).
test('the audit log search box is 543px wide', () => {
  const css = readFileSync(new URL('../src/pages/audit-log.css', import.meta.url), 'utf8')
  assert.equal(css.match(/\.audit-log-search-field \{[^}]*?\bwidth:\s*([^;]+);/)?.[1].trim(), 'min(543px, 100%)')
})

// Figma People: the Invitations columns line up with the Members columns (240 | fill | 140 | 56).
test('the invitation table uses the member table column widths', () => {
  const css = readFileSync(new URL('../src/components/member-list.css', import.meta.url), 'utf8').replace(/\/\*[\s\S]*?\*\//g, '')
  const rules = [...css.matchAll(/([^{}]+)\{([^}]*)\}/g)].map(([, selectors, body]) => ({ selectors: selectors.split(',').map((s) => s.trim()), body }))
  const widthOf = (selector: string) => rules.find((rule) => rule.selectors.includes(selector))?.body.match(/width:\s*([^;]+);/)?.[1].trim()
  for (const column of ['th:first-child', 'th:nth-child(2)', 'th:nth-child(3)', 'th:nth-child(4)']) {
    assert.equal(widthOf(`.invitation-table ${column}`), widthOf(`.member-table ${column}`), column)
  }
  assert.equal(widthOf('.member-table th:nth-child(3)'), '140px')
})

// A flex item cannot shrink below its content by default, so a narrow window would push the Agent panel past the right edge.
test('the page content can shrink so the Agent panel stays inside the window', () => {
  const css = readFileSync(new URL('../src/components/dashboard.css', import.meta.url), 'utf8')
  assert.equal(css.match(/\n\.dashboard-content \{([^}]*)\}/)?.[1].match(/min-width:\s*([^;]+);/)?.[1].trim(), '0')
})
