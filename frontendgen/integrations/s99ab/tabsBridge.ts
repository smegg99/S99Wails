// frontendgen/integrations/s99ab/tabsBridge.ts
// Opaque view transfers between S99AB tab collections and native Wails windows.
import { Events } from '@wailsio/runtime'
import { computed, nextTick, onScopeDispose, ref, shallowRef, watch } from 'vue'
import type { NativeTabDrag, NativeTabFace, NativeTabTrack, WorkspaceTab, TabWorkspace, TabStripGeometry } from '@smegg99/s99ab/tabs'
import { isWails } from './environment'
import {
  TAB_ARRIVE_EVENT,
  TAB_CANCELLED_EVENT,
  TAB_CANCEL_EVENT,
  TAB_DONE_EVENT,
  TAB_DRAG_END_EVENT,
  TAB_DROP_EVENT,
  TAB_HOVER_EVENT,
  TAB_RELEASE_EVENT,
  TAB_TRACK_EVENT,
  WINDOWS_CHANGED_EVENT,
  WINDOW_BLOCKED_EVENT,
  WINDOW_CLOSE_EVENT,
  WINDOW_RESUME_EVENT,
} from './names'

export interface WindowInfo { name: string, label: string, ready: boolean }
export interface WindowOffer {
  id: string
  source: string
  target: string
  tab: string
  slot: number
  payload: unknown
  claimed: boolean
}
/** face is the source page's NativeTabFace as JSON, on hovers only; x, y are a screen position when positioned (X11). */
export interface WindowDrop { id: string, tab: string, target: string, slot: number, x: number, y: number, positioned: boolean, face?: string }
interface TransferPayload<P> { owner: string, value: P }
/** A screen position for a tear-off; positioned is false when Go does not know where the pointer is. */
interface TearOffPosition { x: number, y: number, positioned: boolean }
/** Starts the id of a view open() sends, which is never a tab of the sending window. */
const VIEW_PREFIX = 'open:'

/** Supply generated bindings; the bridge never imports a consuming app. */
export interface WindowBindings {
  Name: () => Promise<string>
  Ready: (owner: string, title: string, ready: boolean) => Promise<WindowOffer[]>
  List: () => Promise<WindowInfo[]>
  Move: (owner: string, target: string, tab: string, slot: number, payload: string) => Promise<WindowOffer>
  TearOff: (owner: string, tab: string, payload: string, x: number, y: number, positioned: boolean) => Promise<WindowOffer>
  Claim: (owner: string, id: string) => Promise<void>
  Released: (id: string) => Promise<void>
  Cancel: (id: string) => Promise<void>
  CloseReady: (token: string, ready: boolean) => Promise<void>
  BeginDrag: (owner: string, id: string, tab: string, face: string) => Promise<boolean>
  CancelDrag: (id: string) => Promise<void>
  /** True when Go shows the picture at the pointer everywhere, inside this window too. */
  DragImage: (id: string, png: string, scale: number, x: number, y: number) => Promise<boolean>
  Close: (owner: string) => Promise<void>
  Strip: (geometry: TabStripGeometry) => Promise<void>
}
export interface DesktopTabsOptions<T extends WorkspaceTab, P> {
  bindings: WindowBindings
  workspace: TabWorkspace<T> & { release: (id: string) => void }
  owner: () => string
  title: string
  layoutReady: () => boolean
  flush: () => Promise<void>
  settle: () => Promise<void>
  capture: (tab: T) => P
  adopt: (payload: P, id: string, slot: number) => Promise<void>
  blocked: (tab: T) => string | undefined
  errorKey: (error: unknown) => string
  report: (operation: string, error: unknown) => void
  /** Whether a secondary window left with only pinned tabs by a move closes. */
  closeEmptied: () => boolean
  /** The tabs that move with tab, in strip order, tab included; by default tab alone. */
  group?: (tab: T) => T[]
  /** Event transport can also be injected for host integration tests. */
  events?: (name: string, callback: (event: { data: unknown }) => void) => () => void
}

export function bridgeDesktopTabs<T extends WorkspaceTab, P>(options: DesktopTabsOptions<T, P>) {
  const bindings = options.bindings
  const ws = options.workspace
  const group = options.group ?? ((tab: T) => [tab])
  const cleanup: (() => void)[] = []
  const listen = (name: string, callback: (event: { data: unknown }) => void) => {
    cleanup.push((options.events ?? Events.On)(name, callback))
  }
  onScopeDispose(() => {
    cancelDrag()
    for (const dispose of cleanup) dispose()
  })
  const name = ref('')
  const list = shallowRef<WindowInfo[]>([])
  const closing = ref(false)
  const incoming = shallowRef<WindowDrop | null>(null)
  const dragging = ref('')
  /** Where the native drag, not the page, last saw the pointer of this window's drag. */
  const track = shallowRef<NativeTabTrack | null>(null)
  /** The current drag's BeginDrag: its picture is sent only once Go holds the drag. */
  let begun: Promise<boolean> = Promise.resolve(false)
  /** The drag whose picture Go shows at the pointer everywhere (Wayland), so the page draws none. */
  const pictured = ref('')
  const failure = ref('')
  const transfers = new Map<string, string>()
  const pending = shallowRef<Record<string, WindowOffer>>({})
  const handling = new Set<string>()
  /** This window's releases still running; an emptied window closes only after the last. */
  const releasing = new Set<string>()
  const finished = new Set<string>()
  let installed = false
  const owner = options.owner
  let title = options.title
  // A view open() sent moves no tab out of this window: there is no move to cancel.
  const cancellable = computed(() => Object.values(pending.value).filter(offer => offer.source === name.value && !offer.claimed && !offer.tab.startsWith(VIEW_PREFIX)))
  const remember = (offer: WindowOffer) => {
    pending.value = { ...pending.value, [offer.id]: offer }
  }
  function forget(id: string) {
    const rest = { ...pending.value }
    delete rest[id]
    pending.value = rest
    transfers.delete(id)
    finished.add(id)
  }
  watch(owner, () => {
    pending.value = {}
    transfers.clear()
    finished.clear()
    closing.value = false
    incoming.value = null
    if (dragging.value) void bindings.CancelDrag(dragging.value)
    dragging.value = ''
    track.value = null
    failure.value = ''
  })

  async function arrive(offer: WindowOffer) {
    if (offer.target !== name.value || offer.claimed || handling.has(offer.id) || finished.has(offer.id)) return
    const payload = offer.payload as TransferPayload<P>
    if (payload.owner !== owner()) return
    handling.add(offer.id)
    remember(offer)
    try {
      const id = `transfer:${offer.id}`
      await options.adopt(payload.value, id, offer.slot < 0 ? ws.tabs.length : offer.slot)
      transfers.set(offer.id, id)
      await nextTick()
      await options.flush()
      if (payload.owner !== owner()) return
      await bindings.Claim(payload.owner, offer.id)
      // Claimed, the view is this window's. A Ready answer sent before the claim can still list the offer unclaimed;
      // claiming it again after the source released it fails, so the offer is finished here before TAB_DONE says so.
      forget(offer.id)
    }
    catch (err) {
      failure.value = options.errorKey(err)
    }
    finally {
      handling.delete(offer.id)
    }
  }

  async function release(offer: WindowOffer) {
    if (offer.source !== name.value || !offer.claimed || handling.has(offer.id) || finished.has(offer.id)) return
    if ((offer.payload as TransferPayload<P>).owner !== owner()) return
    handling.add(offer.id)
    releasing.add(offer.id)
    remember(offer)
    // A view sent by open() is not a tab here: there is nothing to remove and no emptied window to close.
    const view = offer.tab.startsWith(VIEW_PREFIX)
    if (!view) {
      ws.release(offer.tab)
      await nextTick()
    }
    try {
      await options.flush()
      await bindings.Released(offer.id)
    }
    catch (err) {
      failure.value = options.errorKey(err)
      return
    }
    finally {
      handling.delete(offer.id)
      releasing.delete(offer.id)
    }
    // Only once released, and after the window's other releases: the window cannot close while an offer is open.
    if (!view && releasing.size === 0 && name.value !== 'main' && options.closeEmptied() && ws.tabs.every(tab => tab.pinned)) {
      await bindings.Close(owner()).catch(err => options.report('window close', err))
    }
  }

  async function ready(phrase?: string) {
    if (phrase !== undefined) title = phrase
    if (!isWails()) return
    const pending = await bindings.Ready(owner(), title, options.layoutReady())
    list.value = await bindings.List()
    for (const offer of pending) {
      // The answer can be older than an offer this window has since finished (claimed, released or cancelled).
      if (finished.has(offer.id)) continue
      remember(offer)
      if (offer.claimed) await release(offer)
      else await arrive(offer)
    }
  }

  async function init() {
    if (installed || !isWails()) return
    installed = true
    const blockKeys = (event: KeyboardEvent) => {
      if (!closing.value) return
      event.preventDefault()
      event.stopImmediatePropagation()
    }
    window.addEventListener('keydown', blockKeys, true)
    cleanup.push(() => window.removeEventListener('keydown', blockKeys, true))
    // Listeners exist before Ready, so the new window cannot miss an offer.
    listen(WINDOWS_CHANGED_EVENT, (event) => {
      list.value = event.data as WindowInfo[]
    })
    listen(TAB_ARRIVE_EVENT, (event) => {
      void arrive(event.data as WindowOffer)
    })
    listen(TAB_RELEASE_EVENT, (event) => {
      void release(event.data as WindowOffer)
    })
    listen(TAB_CANCEL_EVENT, (event) => {
      const id = transfers.get(event.data as string)
      if (id) ws.release(id)
      forget(event.data as string)
      void options.flush().catch((err) => {
        failure.value = options.errorKey(err)
      })
    })
    listen(TAB_CANCELLED_EVENT, (event) => {
      const offer = event.data as WindowOffer
      const tab = ws.tabs.find(tab => tab.id === offer.tab)
      if (tab) tab.moving = false
      forget(offer.id)
    })
    listen(TAB_DONE_EVENT, event => forget(event.data as string))
    listen(TAB_HOVER_EVENT, event => (incoming.value = event.data as WindowDrop | null))
    listen(TAB_TRACK_EVENT, (event) => {
      if (dragging.value) track.value = event.data as NativeTabTrack
    })
    listen(TAB_DRAG_END_EVENT, () => {
      dragging.value = ''
      track.value = null
    })
    listen(TAB_DROP_EVENT, (event) => {
      const drop = event.data as WindowDrop
      if (drop.id !== dragging.value) return
      dragging.value = ''
      track.value = null
      const tab = ws.tabs.find(tab => tab.id === drop.tab)
      if (!tab) return
      if (drop.target === name.value) {
        reorder(tab, drop.slot)
        ws.activate(tab.id)
      }
      else void move(tab, drop.target, drop.slot, drop.target ? undefined : { x: drop.x, y: drop.y, positioned: drop.positioned })
    })
    listen(WINDOW_BLOCKED_EVENT, (event) => {
      failure.value = event.data as string
    })
    listen(WINDOW_RESUME_EVENT, () => {
      closing.value = false
    })
    listen(WINDOW_CLOSE_EVENT, async (event) => {
      closing.value = true
      failure.value = ''
      try {
        // Finish a field's ordinary blur save before closing its native view.
        if (document.activeElement instanceof HTMLElement) document.activeElement.blur()
        await options.settle()
        await options.flush()
        await bindings.CloseReady(event.data as string, true)
      }
      catch (err) {
        closing.value = false
        failure.value = options.errorKey(err)
        await bindings.CloseReady(event.data as string, false).catch(error => options.report('window close', error))
      }
    })
    name.value = await bindings.Name()
    await ready()
  }

  /** Lands tab's group at slot (an index among the other tabs, as ws.move takes it) in strip order. */
  function reorder(tab: T, slot: number) {
    const members = new Set([tab.id, ...group(tab).filter(member => !member.pinned && !member.moving).map(member => member.id)])
    const strip = () => ws.tabs.map(other => other.id)
    let anchor = strip().filter(id => id !== tab.id).slice(0, Math.max(slot, 0)).filter(id => !members.has(id)).at(-1)
    for (const id of strip().filter(id => members.has(id))) {
      const others = strip().filter(other => other !== id)
      ws.move(id, anchor === undefined ? 0 : others.indexOf(anchor) + 1)
      anchor = id
    }
  }

  /** Moves tab and the tabs that go with it (options.group). */
  function move(tab: T, target = '', slot = -1, position?: TearOffPosition) {
    return moveTabs(group(tab), target, slot, position)
  }

  /**
   * Sends tabs, in order, to one window: the first by TearOff when position is given, else by Move; the rest by Move
   * to the window the first went to, each one slot further. A refused transfer stops the group there.
   */
  async function moveTabs(tabs: T[], target = '', slot = -1, position?: TearOffPosition) {
    const [first, ...rest] = tabs
    if (!first || first.pinned || first.moving) return
    const blocked = options.blocked(first)
    if (blocked) {
      failure.value = blocked
      return
    }
    const moveOwner = owner()
    failure.value = ''
    const going = [first]
    for (const tab of rest) {
      if (tab.pinned || tab.moving || going.includes(tab)) continue
      const refused = options.blocked(tab)
      if (refused) failure.value = refused
      else going.push(tab)
    }
    for (const tab of going) tab.moving = true
    const stop = (from: number) => {
      for (const tab of going.slice(from)) tab.moving = false
    }
    let index = 0
    try {
      await options.settle()
      let destination = target
      for (; index < going.length; index++) {
        if (owner() !== moveOwner) {
          stop(index)
          return
        }
        const tab = going[index]!
        const payload = JSON.stringify({ owner: moveOwner, value: options.capture(tab) } satisfies TransferPayload<P>)
        const offer = index === 0 && position
          ? await bindings.TearOff(moveOwner, tab.id, payload, position.x, position.y, position.positioned)
          : await bindings.Move(moveOwner, destination, tab.id, slot < 0 ? -1 : slot + index, payload)
        if (!finished.has(offer.id)) remember(offer)
        destination = offer.target
      }
    }
    catch (err) {
      stop(index)
      failure.value = options.errorKey(err)
    }
  }

  /** Opens a view that is not a tab here (payload as adopt takes it) in a new window, or in target. */
  async function open(payload: P, target = '') {
    const id = `${VIEW_PREFIX}${crypto.randomUUID()}`
    const value = JSON.stringify({ owner: owner(), value: payload } satisfies TransferPayload<P>)
    failure.value = ''
    try {
      const offer = target
        ? await bindings.Move(owner(), target, id, -1, value)
        : await bindings.TearOff(owner(), id, value, 0, 0, false)
      if (!finished.has(offer.id)) remember(offer)
    }
    catch (err) {
      failure.value = options.errorKey(err)
    }
  }

  async function retry() {
    failure.value = ''
    try {
      await ready()
    }
    catch (err) { failure.value = options.errorKey(err) }
  }

  async function cancel(id: string) {
    try {
      await bindings.Cancel(id)
    }
    catch (err) {
      failure.value = options.errorKey(err)
      await retry()
    }
  }

  async function beginDrag(tab: T, face: NativeTabFace): Promise<boolean> {
    if (tab.moving || tab.pinned || closing.value || options.blocked(tab) || !isWails()) return false
    const id = crypto.randomUUID()
    dragging.value = id
    track.value = null
    try {
      begun = bindings.BeginDrag(owner(), id, tab.id, JSON.stringify(face))
      const supported = await begun
      if (dragging.value !== id) {
        await bindings.CancelDrag(id)
        return supported
      }
      return supported
    }
    catch (err) {
      dragging.value = ''
      failure.value = options.errorKey(err)
      return true
    }
  }
  function cancelDrag() {
    const id = dragging.value
    dragging.value = ''
    track.value = null
    if (id) void bindings.CancelDrag(id).catch(err => (failure.value = options.errorKey(err)))
  }
  const dragHooks = computed<NativeTabDrag<T> | undefined>(() => isWails()
    ? {
        incoming: incoming.value && { slot: incoming.value.slot, face: readFace(incoming.value.face) }, dragging: dragging.value, closing: closing.value, track: track.value,
        pictured: !!dragging.value && pictured.value === dragging.value,
        allowed: tab => !options.blocked(tab), beginDrag, cancelDrag,
        image: (png, scale, x, y) => {
          const id = dragging.value
          void begun.catch(() => false).then(supported => supported && dragging.value === id ? bindings.DragImage(id, png, scale, x, y) : false)
            .then((everywhere) => {
              if (everywhere) pictured.value = id
            })
            .catch(err => options.report('tab drag image', err))
        },
        tearOff: (tab) => { void move(tab, '', -1, { x: 0, y: 0, positioned: false }) },
        strip: (geometry) => { void bindings.Strip(geometry).catch(err => options.report('tab strip', err)) },
      }
    : undefined)
  return { name, list, closing, failure, incoming, dragging, dragHooks, cancellable, init, ready, move, moveTabs, open, retry, cancel, beginDrag, cancelDrag }
}

/** The face another window sent, or none when it is missing or malformed. */
function readFace(raw?: string): NativeTabFace | undefined {
  if (!raw) return undefined
  try {
    const face = JSON.parse(raw) as Partial<NativeTabFace> | null
    return typeof face?.title === 'string' && typeof face.icon === 'string' ? face as NativeTabFace : undefined
  }
  catch {
    return undefined
  }
}
