# Keysy tokens

Tokens are the design variables. The theme is their light and dark values. Figma file keysy-dashboard is the source: the `Keysy · Dashboard` and `Keysy · Dashboard · Dark` collections and the `Keysy/*` and `Keysy Dark/*` text styles. [tokens.css](tokens.css) is the shared file that dashboard and web import, and the only code source for token values. [web.css](web.css) holds only landing page values from the `Keysy / Web` collection in Figma file keysy-web. The wiki generates its theme from `tokens.css` in `wiki/design-tokens.ts`.

| Role | Token |
| --- | --- |
| Page background | `bg` |
| Panel background | `surface` |
| Menu background | `menu` |
| Popover and dialog background | `raised` |
| Primary text | `text` |
| Secondary text | `muted` |
| Accent text, icons, landing page eyebrow labels, and inline code | `accent` |
| Primary button | `button` |
| Logo symbol | `logo` |
| Primary button hover | `button-hover` |
| Primary button text | `on-button` |
| Selected or subtle background | `soft` |
| Selected or hover background in a menu | `menu-soft` |
| Decorative divider | `line` |
| Divider and border in a menu | `menu-line` |
| Tooltip background | `tooltip` |
| Tooltip text | `on-tooltip` |
| Input border and path separator | `line-strong` |
| Search box border | `search-line` |
| Table row hover background | `hover` |
| Table header background | `table-header` |
| Destructive text, icons, and buttons | `danger` |
| Destructive background | `danger-bg` |
| Invalid input halo | `danger-ring` |
| Invalid input halo while focused | `danger-ring-focus` |
| Avatar background | `avatar-bg` |
| Avatar text | `avatar-text` |
| Glow | `glow` |

Text input borders and `/` separators use `line-strong`. Page search boxes use
`search-line`. Card and table dividers use `line`.

Menus use `menu`. Popovers and dialogs use `raised`. All of them have a shadow.
In dark mode, `menu` and `raised` are lighter than `surface`, so the layer reads
above the page without the shadow.
Segmented controls have no track fill and a `line` border. The selected segment
uses `soft`, with no shadow. In a menu, they use `menu-line` and `menu-soft`.

Navigation group labels use `text`. Selected sidebar items use `text` on `soft`,
with no blue text or background tint. Dashboard section headings use `text`, so
blue marks only links, icons, and interactive states. Landing page eyebrow labels
and inline code such as directory names use `accent`. Keep code block syntax
colors unchanged.

In dark mode, every font weight is 40 lower. Geist and Geist Mono are variable
fonts, so these weights render exactly.

Figma has no radius, shadow, or motion variables. `tokens.css` holds these values.
