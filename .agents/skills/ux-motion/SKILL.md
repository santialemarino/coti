---
name: ux-motion
description: Interaction states (focus-visible, hover, active, disabled), motion and animation, elevation, and reduced motion for Coti's frontend. Use when creating or restyling any component or page in apps/backoffice, apps/webapp, or packages/ui.
---

# UX and motion (Coti frontend)

Applies to every component and page in `apps/backoffice`, `apps/webapp` and `packages/ui`. Load
alongside `web-components-pages` (how to build it) and `web-structure` (where it goes).

The token reference — the ramps, the contrast figures, the full utility tables — is
[docs/technical/design-system.md](../../../docs/technical/design-system.md). This skill is the rules.

## Coti's motion has one register

Both apps are tools, not marketing. The backoffice is where a rep works all day; the webapp is where
a customer reads a quote and answers it. Neither wants spectacle. **Motion here is feedback and
orientation only** — a state change that would otherwise be a hard cut, a reveal that would otherwise
snap, an entrance that orients someone on a result screen.

There is no scroll-reveal, no parallax, no ambient loop, no decorative hover-float anywhere in Coti.
If a motion does not answer "what just happened?" or "where am I?", it does not ship.

**The one exception is the backoffice's `(public)` site** (the landing and the legal pages), which is
the only surface in Coti that is marketing rather than a tool. There, and nowhere else, content
enters: every page's opening screen rises in on load, and each group further down rises in the first
time it scrolls into view, its items one after another. Mark an element with `revealItem(index)`
(`app/(public)/_components/reveal-item.ts`) and wrap a group that may start below the fold in `Reveal`;
the motion itself is CSS in `@repo/ui`'s styles, with the rest of the motion layer. The rules that make it safe: the load
entrance is pure CSS, so a typed URL animates and content never waits on JavaScript; a group is only
held hidden once hydrated and only while still below the fold; it never replays on scrolling back;
the gap between items is `--stagger-reveal`; it is opacity and translate only; and reduced motion
removes all of it. Parallax, loops and hover-floats stay banned there too.

## Interaction states

Every interactive element gets **all four** that apply: hover, active, focus-visible, disabled.
Audit each one you add. A control with a hover and no focus-visible is unfinished.

### focus-visible — never the browser default, and never colour alone

Always `outline-none`, then replace it. There are exactly two treatments, chosen by what the element
_is_:

- **Surfaces** — buttons, inputs, selects, cards you can click, segmented items, table rows you can
  activate. These get **the ring**:
  `outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/45`.
  For an input the ring belongs on the bordered container via `focus-within:`, not on the `<input>`,
  because the ring has to trace the box the user sees. Variant-tinted rings follow the variant
  (`focus-visible:ring-danger/40` on a destructive button). Inside a segmented group add
  `focus-visible:z-10`, or the neighbour clips the ring.
- **Icon-only and inline text triggers** — a dialog's ✕, a row action, a reveal toggle, a sort header,
  a text link. These get **a colour shift plus the bump**, and no rectangular ring:

  ```tsx
  // The focusable element owns a named group; the icon inside carries the bump.
  className="group/clear outline-none transition-colors duration-200 ease-out-soft
             text-foreground-subtle hover:text-foreground focus-visible:text-foreground"
  //   …and on the icon:
  className="group-focus-visible/clear:animate-focus-bump"
  ```

  **The colour shift is not optional**, because the bump is a one-shot: it ends, and once it does
  nothing marks the focused element unless something persistent does. Note the reason is _not_ reduced
  motion — Coti's gate deliberately keeps the bump for a user who asked for less movement, since it is
  functional feedback. This is the one rule in this skill most likely to be forgotten; check it on
  every icon-only control you write.

  **`InlineLink` is the one deliberate exception.** Its focus signal is the bump alone, because focus
  reading differently from hover is the point there, so a focused link is indistinguishable from an
  unfocused one once the bump ends. That is known and accepted — do not add a colour shift to it.

The bump comes in three intensities: `animate-focus-bump` (→1.5, icon-only buttons),
`animate-focus-bump-soft` (→1.15, inline icons), `animate-focus-bump-subtle` (→1.05, text links,
where more movement reads as a glitch).

**A one-shot bump is for a control you focus and leave; a control you sit on and press repeatedly gets
a held scale instead** — `transition-[scale]` plus `group-hover/x:scale-110
group-focus-visible/x:scale-110`. A keyframe that returns to rest stops signalling the moment it ends,
so the password reveal and the search clear hold 1.1 while the dialog close and the sort header, which
you focus once and move on from, keep the 1.5 one-shot.

Keyboard focus must be **as visible as hover**. Tab through what you built.

### hover, active, disabled

- **Pair every hover with a matching focus-visible.** Never signal interactivity with colour alone —
  add the underline, the shape change, or the elevation step too.
- **A press is a colour step, never a scale.** `active:bg-primary-active`, `active:bg-surface-active`
  — one rung deeper than the hover, and the box stays where it is. A control that shrinks under the
  pointer moves its own edges away from it: a press started a few pixels inside the border releases
  outside the shrunken box, so the browser dispatches the click on the **parent** and the control
  lights up and does nothing. It is worst on exactly the widest controls — a full-width select, a
  table row — where the press also reads as the deepest. The bug and the "too much movement" are the
  same line of CSS.
- **Hover and press stay in one family, one step apart.** A neutral hover that jumps to a brand tint
  on press reads as a different control answering, because nothing carries from one frame to the
  next. Pick the hover fill, then pick its next rung down.
- **A hover fill has to clear the surface it is painted on.** `muted` sits within half a point of
  lightness of the page wash, so it reads on a white card and vanishes on a settings page — and the
  one screen with the most entries to scan is the one where hover stops working. Anything that may
  sit on either ground uses `surface-hover` / `surface-active`, which clear both. Measure it: sample
  `getComputedStyle` on the element and on `body` and compare L\*, rather than trusting the swatch.
- **`:active` covers pointer and Space, never Enter** —
  browsers fire a button's click on Enter without ever matching `:active`, so an Enter press is
  acknowledged by the focus ring and by whatever the action does, not by the press state. That is
  native behaviour, not a missing style; don't go looking for the bug.
- **`disabled:pointer-events-none disabled:opacity-50`**, and `aria-disabled:` the same where the
  element must stay focusable. Cursor comes free — `button:not([disabled])` gets `cursor-pointer`
  from the base layer.
- **Never disable a control to explain why it is unavailable.** A Radix tooltip does not fire on a
  disabled trigger, so the explanation becomes unreachable exactly when it is needed. Hide the action
  and render something that explains the absence.

### Transitions enumerate their properties

`transition-[color,background-color,border-color,box-shadow] duration-200 ease-out-soft` — not
`transition-all`, which also animates layout and makes a resize look like it is wobbling.

**An enumerated list must name the property the utility actually sets, and for the transform family
that is never `transform`.** Tailwind v4 compiles `scale-*`, `translate-*` and `rotate-*` to the
individual CSS properties `scale`, `translate` and `rotate`:

```css
.scale-50    { …; scale: var(--tw-scale-x) var(--tw-scale-y) }
.rotate-180  { rotate: 180deg }
.-translate-y-1 { translate: 0 calc(var(--spacing) * -1) }
```

So `transition-[opacity,transform]` next to `scale-0`/`scale-100` compiles fine, generates a valid
rule, and animates **nothing** — the crossfade snaps and no tooling warns you. Write
`transition-[opacity,scale]`, `transition-[color,translate]`, `transition-[color,rotate]`.

This is the single easiest mistake to make in this skill and the hardest to see, because the end state
is correct and only the interpolation is missing. Two ways to stay safe:

- **`transition-transform` is fine** — v4 expands it to `transform, translate, scale, rotate`, which
  is why `Switch`'s thumb travels correctly. Reach for it when you are animating the whole family.
- **When you touch any `transition-[…]`, re-read every utility on that element** and confirm each
  animated property is named. Verify in the browser by sampling `getComputedStyle` mid-flight, not by
  reading the class list — a snapped animation and a working one look identical at rest.

## Motion tokens — never hardcode a duration

`duration-150` / `duration-200` / `duration-300` / `duration-500` in classes; `MOTION.fast` /
`.default` / `.slow` / `.slower` from `@repo/ui/lib` for `motion/react`; `--duration-*` and
`--ease-*` in raw CSS. One set of numbers, three consumers.

| Use                                      | Duration |
| ---------------------------------------- | -------- |
| icon swaps, hover feedback, chips        | 150ms    |
| most state changes, open/close, reveals  | 200ms    |
| height reveals, crossfades between steps | 300ms    |
| page-level entrances                     | 500ms    |

Easing is `ease-out-soft` for entrances and most state changes, `ease-in-out-soft` for something that
travels out and back, and `ease-out-back` for something arriving into place, which overshoots its
target and settles. If you need a duration or a curve that isn't here, add a token — don't inline one.

**An overshoot belongs in the easing, never in an extra keyframe stop.** `ease-out-soft` covers most
of its progress in the first third of its duration, so a `60% { scale: 1.06 }` stop is reached in the
first ~50ms of a 420ms animation and then crawls back for the remaining 370ms — which reads as a snap
followed by a drift, not a settle. Two keyframes plus `ease-out-back` keeps the peak mid-flight where
the eye expects it. Note the overshoot scales with the travel distance: `0.75 → 1` under
`--ease-out-back` peaks around 1.027, while `0.8 → 1` peaks at 1.010 and is invisible. Measure it.

## Open and close are both animations

**Close is the direction users see most, and the one most often left out.** Every overlay in
`@repo/ui` already animates both ways; if you build one, declare both:

```
data-[state=open]:animate-in  data-[state=open]:fade-in-0  data-[state=open]:zoom-in-95
data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-95
```

Directional slides need the exit too (`slide-out-to-top-2` alongside `slide-in-from-top-2`), or the
panel enters from the trigger and then dissolves in place.

- **An anchored panel fades and slides; it never zooms.** A zoom scales from the transform origin, so
  on a surface pinned by one corner the opposite edge travels — and on a dropdown as wide as its
  trigger, a `zoom-in-95` is a 16px width change that reads as the list being measured and resized
  rather than as it arriving. Popovers, dropdown menus and comboboxes get `fade-in-0` plus the
  directional slide. A **dialog keeps its zoom**: centred, the same motion reads as depth.
- **A panel sized from a Radix CSS variable is one frame late.** `--radix-popover-trigger-width` is
  published after a `ResizeObserver` has measured the trigger, so `w-(--radix-popover-trigger-width)`
  paints once at the content's own width and snaps to the trigger's on the next frame. Measure the
  trigger in the same event that opens the panel and pass the width inline; the CSS variable stays as
  the fallback. Verify by sampling the panel's width per frame in one `requestAnimationFrame` loop —
  the first frame must already be the trigger's width.
- **A dialog that changes size between steps animates `max-width`.** Both step widths are concrete
  values, so `transition-[max-width] duration-300` interpolates; there is no previous value on mount,
  so the entrance is unaffected. The height half of the same problem is not a transition: a panel
  whose content arrives after the dialog does must reserve its height (a fixed box with skeletons),
  or the dialog grows into its own result and reads as assembling itself on screen.
- **An outside click closes unless it would discard work.** Key `closeOnClickOutside` on whether the
  body is dirty, never on which step is showing: a step that refuses to close while empty reads as a
  stuck dialog, and one that closes over a half-filled form loses it. Have each step report its own
  dirtiness upward.
- **Reuse the primitives** — `Dialog`, `Popover`, `DropdownMenu`, `Sheet`, `Tooltip`, `Collapsible`,
  `Combobox`. Don't hand-roll an overlay.
- **Under reduced motion both directions collapse**, which is also why the exit needs no special
  handling there: Radix decides whether to hold a closing element by reading its computed animation
  name, so `animation: none` unmounts it at once instead of stranding it.
- **Radix `Select` is deliberately not in the design system.** It has no exit presence, so it snaps
  shut. `Combobox` is the one dropdown; reach for it every time.
- **A dialog must keep its content mounted through the exit.** `DialogContent` and `SheetContent`
  render the children they had when last open for as long as they are closing, so a caller that
  closes and resets in one commit — clears the row, drops `pending`, flips a mode — does not relabel
  the dialog mid-fade. That covers what renders _inside_ the content; a value read outside it (a
  dialog chosen by a nulled mode, a parent that unmounts the whole `Dialog`) still has to be held by
  the caller, with `useHeldWhileClosed(value, open)` from `@repo/ui/hooks`. Reset a form when the
  dialog **opens**, never when it closes.
- **Crossfade between mutually exclusive stages** (a form and its result, a loading state and its
  content) with `AnimatePresence mode="wait"`, so the incoming stage waits for the outgoing one.
  `AuthStage` is the reference.
- **A held exit only works when nothing outside the stage changes with it.** `mode="wait"` keeps
  the outgoing children mounted, so anything that swaps in the same state change but renders
  _outside_ the animated box — a step label, a description, the submit button — is already showing
  the next stage while the box still shows the previous one. That frame is incoherent, and a click
  in it acts on the stage the caller cannot see. When siblings change too, make the swap atomic
  (`key` the box and animate the entrance only) and reserve the crossfade for a stage that owns
  everything it changes.
- **A swap that unmounts the focused element drops focus to the body.** Tabbing then restarts from
  the top of the page and a screen reader is told nothing happened, so move focus into the incoming
  stage — onto whatever the caller has to act on. Not on a first render, which would skip the
  heading.
- **Something that folds and unfolds on a press uses a spring, not a duration** — `SPRING.expand` /
  `SPRING.collapse` from `@repo/ui/lib`, and `STAGGER` when a list fans out. A press mid-flight then
  reverses from where things are instead of restarting, and folding does not bounce. Items that only
  change place travel with `layout="position"`: a size animation would scale-correct the text inside
  them, so any size they change snaps instead. A list that scrolls on its own needs `layoutScroll` on the
  scrolling element, or every move is measured against the wrong origin. The queue's status stacks
  (`RfqQueueGroup`) are the reference.
- **A screen swap on navigation is a view transition, and it fades through rather than crossing.**
  A page unmounts on the frame its route changes, so no React exit can run; `ScreenFade` wraps the
  content in React's `<ViewTransition name="screen">` (Next's `experimental.viewTransition`) keyed
  by path, and the `screen` rules in `@repo/ui`'s styles fade the old screen out by 40% and the new
  one in from there — two unrelated screens never overlap — on the column's curve and duration. The
  root's snapshots are dropped so everything else, the column's slide included, stays live. Keep
  `pointer-events: none` on `::view-transition`, or the overlay swallows every click for the swap;
  even so the captured screen is not hit-tested until it ends, which the fade-through makes moot.
  **Live is not on top**: the captured screen paints in an overlay above the whole page, so a fixed
  or sticky piece it can overlap (the header once scrolled, the phone tab bar) is captured too
  under its own name, its old image dropped and its new one live and unanimated (`shell-*`).
- **A navigation keeps the old screen until the new one is ready.** Never add a `loading.tsx` in
  either app (a unit test in each refuses one): React keeps a mounted route loading state ~300 ms
  however soon the page is ready, so it blanks the screen and slows every click. In the backoffice
  `NavigationPendingProvider` (protected layout) answers instead: the destination's nav item turns
  active on the click, and only past `NAVIGATION_PENDING_DELAY_MS` (150 ms, `@repo/ui/lib`) a 2px bar
  sweeps across the top and, for another page, the old screen dims to 60% with `aria-busy` and no
  pointer input — focus untouched, the header, column and tab bar still live. Both go in the
  render the URL commits, so a fast navigation shows nothing and the new screen never paints dimmed.
  Links and back/forward need no wiring (a route handler under `/api/` and a `download` link are
  ignored — give a file link `download`); code inside the protected shell that navigates itself
  uses `usePendingRouter()`, never a bare `router.push` (`router.refresh` stays as it is), and a
  query-only navigation (a filter, a page) gets the bar and keeps its screen and its filter values.
  Under reduced motion the bar is a still line and the dim has no transition. An in-page skeleton
  is only for a section inside a fixed-size box whose placeholder matches it exactly; a list with
  no fixed size renders nothing until it arrives.
- **Crossing surfaces is a page fade, not a screen swap.** A navigation between the public site, the
  sign-in screens and the app (`surfaceOf` in the backoffice's routes) fades the whole page in from the
  wash — `SurfaceFade` in the root layout, `animate-surface-in`, 500ms, opacity only (a transform
  would make the page the containing block of the app's fixed header and tab bar). Slower and
  simpler than the in-app fade-through, so the two read as different events. Never on a page load,
  never within one surface, and off under reduced motion.
- **A column that comes and goes with the route lives in the layout, not in the pages.** A page
  unmounts the moment the route changes, so a column it renders can never animate out. Keep it in
  the shared layout, derive open from the pathname, and animate the box's `width` between `0` and a
  fixed value while the column inside keeps that width and rides the box's right edge — it slides
  in whole instead of being squeezed. `ContextColumn` is the reference. Width is a layout property,
  which is acceptable here because the move is the point; measure the frame gaps against a
  production build with the heaviest page beside it. Below `lg` there is no room for both, so the
  column follows list-detail: on its section's landing it is the page (and fades through like
  one), and what it opens takes the page with a named way back — never a drawer or a dropdown.
- **A content-driven size change is not a CSS animation.** `width: auto` cannot be transitioned, so no
  `transition-*` will ever smooth a box that resizes because its text changed — it needs motion's
  `layout`. `PendingButton` is the reference.
- **`mode="wait"` and `layout` do not compose.** Under `wait` the incoming child mounts in a later
  commit that the `layout` parent never re-renders for, so it measures nothing and the resize snaps.
  Use `mode="popLayout"`, which pulls the outgoing child out of flow in the same commit the state
  changes, and give the parent `relative` so the popped child is positioned against it.
- **`layout` is the wrong tool for a box that contains a form.** A layout animation scale-corrects
  its children, which squashes inputs mid-flight. Measure the height and animate it directly
  instead — `AnimatedHeight` in `@repo/ui` is the reference, and four things in it
  are load-bearing:
  - **Arm on the state change, travel on the resize that follows.** They are not the same moment: an
    atomic swap resizes in the commit its key changes, but a crossfade holds the outgoing stage for
    its exit first, so measuring when the key changes reads the size the box already has and
    concludes there is nothing to animate.
  - **Freeze the box at the same moment you arm it, in a layout effect.** A layout effect is the last
    point before the browser paints; a `ResizeObserver` notification is not, because it arrives a
    frame **after** the new size has already been painted. A box left loose between the content
    resizing and the animation taking hold flashes its destination height and then jumps back to
    travel from — measured at two frames plus a 57px reversal before this was added. Skip the freeze
    when the box already carries a height (it is then frozen or mid-travel, and writing to it
    overwrites the frame the travel was about to write), and release it if the swap turns out not to
    change the height at all.
  - **Animate imperatively, from an explicit `[from, to]` pair.** Rendering the old height and then
    the new one is two commits, and the box pins to the first while the second never arrives.
  - **Read the resize through a ref, and never re-create the observer.** Re-observing delivers a
    measurement immediately, and that delivery spends the arm on a size that has not changed yet.
    Release the box to its natural height afterwards, so a message opening under a field still resizes
    it live — that is already smooth, and following it would only make the container lag behind it.
- **Clipping an animated box costs the elevation inside it.** `overflow: hidden` cuts a card's own
  shadow off on all four sides. `overflow: clip` with an `overflow-clip-margin` keeps the clip a few
  pixels outside the border box, so growing content is still contained and the card still reads as
  lifted off the page.
- **A disclosure chevron rotates on open**, driven off the open state, and its transition must name
  **`rotate`** (see the transform-family rule above). Use the shared `DropdownChevron`, not a new one.

## No layout shift

- Micro-interactions animate **transform and opacity only**.
- **Toggling an icon between states stacks both in one grid cell** (`col-start-1 row-start-1`) and
  crossfades with `scale-*`/`opacity-*` — never swap them, which reflows. The password reveal and the
  sort icon are the references.
- **A height reveal is `grid-template-rows` 0fr → 1fr** with `overflow-hidden` on the inner element.
  No JS, no measured pixels. `FormMessage` is the reference.
- **A height animation is only half of an exit.** Whatever is inside has to be held and faded with
  the box, or the words vanish on frame one and an empty box animates its own collapse — which is
  what "the error disappearing is not animated" looks like from the outside, even with the height
  transition working perfectly. Hold the last non-empty body in a ref, fade it with the same duration
  the box uses, and `aria-hidden` the wrapper so a screen reader is not read a rejection that no
  longer applies. `FormMessage` is the reference; the same applies to any panel that empties its
  content on the state change that closes it.
- **Cancel the parent's gap when a collapsible block sits in a flex column.** A collapsed
  height-animated child still contributes the column's `gap`, so it leaves a permanent band of empty
  space. Give the wrapper a negative margin equal to the gap and restore the gap as padding _inside_
  the animated box (`-mt-2` + `pt-2` for a `gap-y-2` parent). Getting this wrong is the difference
  between a form that breathes and one with a mystery 8px under every field.
- **Read visible sections with the page.** During a reread, keep the content with `aria-busy`
  and an appropriately labelled spinner beside the heading. Use `AnimatedHeight` for a late
  section whose contents change height, and `HeightPresence` when a section enters or leaves.
- **Reserve space for conditional content** and use fixed icon sizes.
- **A hover-lift must not move the element that owns the `:hover`.** When it does, the pointer falls
  outside it at the boundary and the state oscillates hover→un-hover forever. Drive the lift from a
  stationary wrapper and move an inner layer. `Card`'s `interactive` deliberately animates elevation
  and border only, for this reason.

## Elevation

Four tokens, tinted with the brand ink: `shadow-e1` (control hairline) → `shadow-e2` (resting card) →
`shadow-e3` (dropdown, popover, hover-lifted card) → `shadow-e4` (dialog, sheet). Never hand-roll a
`shadow-[...]`, and don't skip steps to signal importance — depth means distance from the page, not
priority.

## Reduced motion is a contract, not a courtesy

Honour `prefers-reduced-motion: reduce`. The split:

- **Decorative motion collapses to nothing** — the status halo, the circle's settle, content rises,
  the Collapsible height reveal, and **every overlay's entrance and exit** (`animate-in` /
  `animate-out`, so a dialog, sheet, popover, menu, tooltip or combobox appears and disappears at
  once). The gate for the shared utilities lives in `packages/ui/src/styles/index.css`; a new
  decorative keyframe must be added to it.
- **Functional feedback stays** — the focus bump, the held focus scale, small hover transitions, and
  the spinner and skeleton, which say "still working" where a frozen one would say "stuck".
  Removing these removes the affordance.
- **Anything that animates from invisible must be visible at rest.** With `animation: none` the
  element renders at its base style, so a one-shot that ends invisible needs that end state as its
  base, and anything relying on `both` fill-mode to start hidden must not — or reduced-motion users
  get blank copy.
- **JS-driven motion** uses `useReducedMotion()` from `motion/react` and keeps the same tree, zeroing
  the timings (`duration: reduced ? 0 : MOTION.default`) and dropping `layout`. Do not swap in a plain
  element: motion inlines its own styles during SSR and a swapped element strands them, which is how a
  label ends up permanently invisible.

## Verify what you built

For any UI change, drive it in a real browser with `playwright-cli` (see the `playwright-cli` skill)
rather than reasoning about it.

**Measure motion against a production build, and sample inside the page.** Two things make a browser
pass lie, and both report a broken animation as a clean one:

- **`next dev` is the wrong surface.** It degrades badly under a session's worth of HMR — renders
  reaching minutes — and a starved page cannot run the sampler at frame rate. Use
  `pnpm --filter <app> run build` then `next start` on a fresh port; it serves in ~100ms and does not
  drift. (Never reuse a port a browser has already touched: the network service holds the socket and
  the restart dies with `EADDRINUSE`.)
- **One `page.evaluate` per sample is far too slow.** Each is a round trip, so a dozen samples span
  much longer than the 300ms you are measuring and the first can land after the animation finished —
  which reads as a snap. Run **one** `page.evaluate` containing a `requestAnimationFrame` loop that
  pushes the value per frame and returns the array. Have it record the largest gap between frames and
  throw the run away if that is not ~17ms: a starved sample proves nothing, and its early frames are
  the ones you were going to draw conclusions from.

A snapped animation and a working one are identical at rest, so read the interpolation, never the end
state. Then check, at minimum:

- **Tab through every interactive element.** A ring or a bump on each, no native outline left, nothing
  skipped.
- **Open and close every overlay.** Confirm the exit animates — inspect `data-state="closed"` and
  `getAnimations()` if in doubt, because a missing exit looks like a fast close.
- **Emulate `prefers-reduced-motion: reduce`.** Decorative motion gone, no stray artefacts, copy
  visible, focus feedback intact. **Probe a utility by injecting an element that carries it and
  reading `getComputedStyle().animationName`** — racing a live one is a timing race. But a bare
  probe only answers for utilities Tailwind generated in bare form: `animate-focus-bump` reads
  `none` in _both_ states simply because every call site uses it behind a `group-focus-visible/x:`
  variant. Read that as no information, not as the gate swallowing functional feedback — confirm
  against the gate's own list in `packages/ui/src/styles/index.css`, which names only the decorative
  keyframes.
- **Check contrast** for any new colour pair against `docs/technical/design-system.md`; if a pair
  isn't in the table, compute it before shipping.

## Related skills

- **`web-components-pages`** — component authoring, the type scale, Tailwind class order, forms.
- **`web-structure`** — file placement and the `@repo/ui` promotion rule.
- **`playwright-cli`** — driving the browser.
