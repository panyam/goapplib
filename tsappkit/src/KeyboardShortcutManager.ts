/**
 * Keyboard shortcuts for a page, with a `?` list of them (goapplib issue 290).
 *
 * A shortcut names a key and the modifiers it needs: `l`, `mod+g`, `shift+f`, `Escape`. `mod` is ⌘
 * on a Mac and Ctrl elsewhere, and either one matches it. A shortcut can also wait for a number, as
 * in `c3`: the reader types the key, then digits, then Enter. With `immediateExecution` the command
 * runs as a preview while the digits arrive, and Escape cancels it.
 *
 * The manager calls `preventDefault` only on a key it takes, so the page and the browser keep every
 * other key, ⌘C and Escape included.
 */

import { isInInputContext } from './DOMUtils';

export interface ShortcutConfig {
    /** The key and its modifiers, joined by `+`: `l`, `?`, `Escape`, `ArrowDown`, `mod+g`, `alt+shift+l`. */
    key: string;
    handler: (args?: string) => void;
    description: string;
    /** The heading the help lists the shortcut under. The default is "General". */
    category?: string;
    requiresArgs?: boolean;
    argType?: 'number' | 'string';
    /** Says whether the shortcut takes this event. A refused event is left to the page. */
    contextFilter?: (event: KeyboardEvent) => boolean;
    /** Lets the shortcut fire while the reader types in a field, for a key such as ⌘F. */
    inInputs?: boolean;
    /** Lists the key in the help without handling it, for a key some other code handles. */
    listOnly?: boolean;

    // Preview handlers for immediate execution mode
    previewHandler?: (args?: string) => void;  // Called as the reader types the digits
    cancelHandler?: () => void;               // Called when the reader presses Escape
    executeImmediately?: boolean;             // Override global immediateExecution setting
}

export interface ShortcutManagerConfig {
    /** The shortcuts to start with. `register` adds more later. */
    shortcuts?: ShortcutConfig[];
    /** A selector for the element the help opens in. The default is the body. */
    helpContainer?: string;
    timeout?: number; // ms to return to normal state (current: 3000ms, immediate mode: 300ms)
    immediateExecution?: boolean; // Enable immediate execution with preview
    previewDelay?: number; // ms delay before preview execution (default: 300ms)
    onStateChange?: (state: KeyboardState, command?: string) => void; // Callback when state changes
    /** The key that shows and hides the help. The default is `?`, and null leaves it to the page. */
    helpKey?: string | null;
    /** The help's heading. The default is "Keyboard shortcuts". */
    helpTitle?: string;
}

export enum KeyboardState {
    NORMAL = 'normal',
    AWAITING_ARGS = 'awaiting_args'
}

// Combo is a parsed shortcut key. shift is null when the key does not say. A letter then fires only
// without Shift, and any other character fires either way, since Shift often makes it.
interface Combo {
    key: string;
    mod: boolean;
    ctrl: boolean;
    meta: boolean;
    alt: boolean;
    shift: boolean | null;
}

function parseCombo(spec: string): Combo {
    const parts = spec.split('+');
    let key = parts.pop() ?? '';
    // A spec ending in "+" names the plus key itself, as in "shift++".
    if (key === '' && spec.endsWith('+')) {
        parts.pop();
        key = '+';
    }
    const c: Combo = { key: key.length === 1 ? key.toLowerCase() : key, mod: false, ctrl: false, meta: false, alt: false, shift: null };
    for (const p of parts) {
        switch (p.toLowerCase()) {
            case 'mod': c.mod = true; break;
            case 'ctrl': c.ctrl = true; break;
            case 'meta': case 'cmd': c.meta = true; break;
            case 'alt': case 'option': c.alt = true; break;
            case 'shift': c.shift = true; break;
        }
    }
    return c;
}

function matches(c: Combo, e: KeyboardEvent): boolean {
    const key = e.key.length === 1 ? e.key.toLowerCase() : e.key;
    if (key !== c.key) return false;
    if (e.altKey !== c.alt) return false;
    if (c.mod) {
        if (!(e.metaKey || e.ctrlKey)) return false;
    } else if (e.metaKey !== c.meta || e.ctrlKey !== c.ctrl) {
        return false;
    }
    if (c.shift !== null) return e.shiftKey === c.shift;
    return !/^[a-z]$/.test(c.key) || !e.shiftKey;
}

// TEXT_TYPES are the input types a reader types into, which keep every key.
const TEXT_TYPES = new Set(['', 'text', 'search', 'email', 'number', 'password', 'tel', 'url', 'date', 'datetime-local', 'month', 'time', 'week']);

// focusTakes says the focused element uses the key itself. A text field takes every key. A checkbox,
// a slider or a button takes Space, Enter and the arrows, and leaves a letter to the page, so a
// reader who ticks a box can press a shortcut next.
function focusTakes(target: HTMLElement | null, event: KeyboardEvent): boolean {
    if (!target?.tagName) return false;
    const tag = target.tagName.toLowerCase();
    const control = event.key === ' ' || event.key === 'Enter' || event.key.startsWith('Arrow');
    if (tag === 'input') {
        return TEXT_TYPES.has((target as HTMLInputElement).type.toLowerCase()) || control;
    }
    if (tag === 'button' || tag === 'summary') return control;
    return isInInputContext(target);
}

function isMac(): boolean {
    const nav = globalThis.navigator as (Navigator & { userAgentData?: { platform?: string } }) | undefined;
    const platform = nav?.userAgentData?.platform ?? nav?.platform ?? '';
    return /mac|iphone|ipad/i.test(platform);
}

const KEY_NAMES: Record<string, string> = {
    ArrowUp: '↑', ArrowDown: '↓', ArrowLeft: '←', ArrowRight: '→', Escape: 'Esc', ' ': 'Space',
};

/** comboLabel is how the help writes a shortcut's key, such as "⌘ G" on a Mac or "Ctrl G" elsewhere. */
export function comboLabel(spec: string, mac = isMac()): string {
    const c = parseCombo(spec);
    const out: string[] = [];
    if (c.mod) out.push(mac ? '⌘' : 'Ctrl');
    if (c.ctrl) out.push('Ctrl');
    if (c.meta) out.push(mac ? '⌘' : 'Meta');
    if (c.alt) out.push(mac ? '⌥' : 'Alt');
    if (c.shift) out.push('Shift');
    out.push(KEY_NAMES[c.key] ?? (c.key.length === 1 ? c.key.toUpperCase() : c.key));
    return out.join(' ');
}

const STYLE_ATTR = 'data-tsappkit-keys-style';

// CSS styles the help and the indicator. Each colour and size is a --tsappkit-keys-* variable, so an
// app themes them from its own stylesheet.
const CSS = `
.tsappkit-keys-help { position: fixed; inset: 0; z-index: var(--tsappkit-keys-z, 2147483000); display: flex;
  align-items: center; justify-content: center; background: var(--tsappkit-keys-dim, rgba(2, 6, 23, .5)); }
.tsappkit-keys-panel { width: min(var(--tsappkit-keys-width, 560px), calc(100vw - 32px)); max-height: 80vh; overflow-y: auto;
  padding: 16px 20px; border-radius: var(--tsappkit-keys-radius, 10px); font: var(--tsappkit-keys-font, 14px/1.5 system-ui, sans-serif);
  background: var(--tsappkit-keys-bg, #ffffff); color: var(--tsappkit-keys-fg, #0f172a); box-shadow: 0 12px 32px rgba(0, 0, 0, .3); }
.tsappkit-keys-head { display: flex; align-items: center; justify-content: space-between; margin-bottom: 8px; }
.tsappkit-keys-head h2 { margin: 0; font-size: 1.15em; }
.tsappkit-keys-close { border: 0; background: transparent; color: inherit; font-size: 1.3em; line-height: 1; cursor: pointer; padding: 2px 6px; }
.tsappkit-keys-panel h3 { margin: 12px 0 4px; font-size: 1em; color: var(--tsappkit-keys-muted, #475569); }
.tsappkit-keys-row { display: flex; width: 100%; justify-content: space-between; gap: 16px; padding: 4px 6px; border: 0;
  border-bottom: 1px solid var(--tsappkit-keys-rule, #e2e8f0); background: transparent; color: inherit; font: inherit; text-align: left; }
button.tsappkit-keys-row { cursor: pointer; }
button.tsappkit-keys-row:hover, button.tsappkit-keys-row:focus-visible { background: var(--tsappkit-keys-hover, rgba(37, 99, 235, .1)); }
.tsappkit-keys-panel kbd, .tsappkit-keys-indicator kbd { font: 12px/1.4 ui-monospace, monospace; white-space: nowrap; padding: 1px 6px;
  border-radius: 4px; background: var(--tsappkit-keys-kbd-bg, #e2e8f0); color: var(--tsappkit-keys-kbd-fg, #0f172a); }
.tsappkit-keys-foot { margin: 12px 0 0; font-size: .9em; color: var(--tsappkit-keys-muted, #475569); }
.tsappkit-keys-indicator { position: fixed; top: 16px; right: 16px; z-index: var(--tsappkit-keys-z, 2147483000); padding: 6px 12px;
  border-radius: 8px; font: 13px/1.4 ui-monospace, monospace; background: var(--tsappkit-keys-accent, #2563eb); color: var(--tsappkit-keys-accent-fg, #ffffff); }
@media (prefers-color-scheme: dark) {
  .tsappkit-keys-panel { background: var(--tsappkit-keys-bg, #1e293b); color: var(--tsappkit-keys-fg, #e2e8f0); }
  .tsappkit-keys-panel h3, .tsappkit-keys-foot { color: var(--tsappkit-keys-muted, #94a3b8); }
  .tsappkit-keys-row { border-color: var(--tsappkit-keys-rule, #334155); }
  .tsappkit-keys-panel kbd { background: var(--tsappkit-keys-kbd-bg, #334155); color: var(--tsappkit-keys-kbd-fg, #e2e8f0); }
}
`;

function injectStyle(doc: Document): void {
    if (doc.head.querySelector(`style[${STYLE_ATTR}]`)) return;
    const style = doc.createElement('style');
    style.setAttribute(STYLE_ATTR, '');
    style.textContent = CSS;
    doc.head.prepend(style);
}

function el<K extends keyof HTMLElementTagNameMap>(doc: Document, tag: K, cls?: string, text?: string): HTMLElementTagNameMap[K] {
    const e = doc.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined) e.textContent = text;
    return e;
}

// keyDocument is the document a key was pressed in, which is a popout window's for a key pressed there.
function keyDocument(event: KeyboardEvent): Document {
    const target = event.target as Node | null;
    if (target?.nodeType === 9) return target as Document;
    return target?.ownerDocument ?? event.view?.document ?? document;
}

interface Entry {
    config: ShortcutConfig;
    combo: Combo;
}

export class KeyboardShortcutManager {
    // entries are in registration order, and a key goes to the last one that takes it.
    private entries: Entry[] = [];
    private state: KeyboardState = KeyboardState.NORMAL;
    private current: Entry | null = null;
    private currentArgs: string = '';
    private helpContainer: string | null = null;
    private timeout: number = 3000;
    private timeoutId: number | null = null;
    private helpOverlay: HTMLElement | null = null;
    private indicator: HTMLElement | null = null;
    private immediateExecution: boolean = false;
    private previewDelay: number = 300;
    private previewTimeoutId: number | null = null;
    private isPreviewActive: boolean = false;
    private onStateChange: ((state: KeyboardState, command?: string) => void) | null = null;
    private readonly helpKey: string | null;
    private readonly helpTitle: string;
    private readonly onKeydown = (e: KeyboardEvent) => this.handleKeydown(e);
    // docs are the documents the manager listens to: the page's, and each one listenTo added.
    private readonly docs = new Set<Document>();
    // doc is where the help and the indicator draw: the document of the last key the manager took.
    private doc: Document = document;

    constructor(config: ShortcutManagerConfig = {}) {
        this.helpContainer = config.helpContainer || null;
        this.timeout = config.timeout || 3000;
        this.immediateExecution = config.immediateExecution || false;
        this.previewDelay = config.previewDelay || 300;
        this.onStateChange = config.onStateChange || null;
        this.helpKey = config.helpKey === undefined ? '?' : config.helpKey;
        this.helpTitle = config.helpTitle ?? 'Keyboard shortcuts';
        if (config.shortcuts) this.register(config.shortcuts);
        this.listenTo(document);
    }

    /**
     * Listens for keys in another document too, such as a popout window's, and returns a function
     * that stops. A key pressed there goes through the same shortcuts, and the help and the number
     * indicator show in that document. Stopping hides them if they're showing there, so call it
     * before the window closes. Listening to a document twice changes nothing. `destroy` stops
     * every document.
     */
    public listenTo(doc: Document): () => void {
        if (!this.docs.has(doc)) {
            this.docs.add(doc);
            doc.addEventListener('keydown', this.onKeydown);
        }
        return () => {
            if (!this.docs.delete(doc)) return;
            doc.removeEventListener('keydown', this.onKeydown);
            if (this.helpOverlay?.ownerDocument === doc || this.indicator?.ownerDocument === doc) this.resetState();
            if (this.doc === doc) this.doc = document;
        };
    }

    /**
     * Adds shortcuts, and returns a function that removes them again. A key several shortcuts share
     * goes to the one registered last whose contextFilter accepts the event, so a popup registers its
     * keys over the page's while it is open.
     */
    public register(shortcuts: ShortcutConfig | ShortcutConfig[]): () => void {
        const added = (Array.isArray(shortcuts) ? shortcuts : [shortcuts]).map((config) => ({ config, combo: parseCombo(config.key) }));
        this.entries.push(...added);
        this.renderHelp();
        return () => {
            this.entries = this.entries.filter((e) => !added.includes(e));
            this.renderHelp();
        };
    }

    /** The shortcuts registered, in registration order. */
    public list(): readonly ShortcutConfig[] {
        return this.entries.map((e) => e.config);
    }

    private handleKeydown(event: KeyboardEvent): void {
        if (event.defaultPrevented) return;
        const from = keyDocument(event);
        const typing = focusTakes(event.target as HTMLElement | null, event);

        if (event.key === 'Escape' && (this.helpOverlay || this.state !== KeyboardState.NORMAL)) {
            event.preventDefault();
            if (this.immediateExecution && this.isPreviewActive) {
                this.cancelCurrentPreview();
            }
            this.resetState();
            return;
        }

        if (this.state === KeyboardState.AWAITING_ARGS) {
            if (!typing) this.handleAwaitingArgsState(event);
            return;
        }

        const entry = this.find(event, typing);
        if (entry) {
            event.preventDefault();
            if (entry.config.requiresArgs) {
                this.doc = from;
                this.state = KeyboardState.AWAITING_ARGS;
                this.current = entry;
                this.currentArgs = '';
                this.updateStateIndicator();
                this.startTimeout();
                this.onStateChange?.(this.state, entry.config.key);
            } else {
                this.executeShortcut(entry.config);
            }
            return;
        }

        if (!typing && this.helpKey && event.key === this.helpKey && !event.metaKey && !event.ctrlKey && !event.altKey) {
            event.preventDefault();
            this.toggleHelp(from);
        }
    }

    private find(event: KeyboardEvent, typing: boolean): Entry | null {
        for (let i = this.entries.length - 1; i >= 0; i--) {
            const e = this.entries[i];
            if (e.config.listOnly || (typing && !e.config.inInputs) || !matches(e.combo, event)) continue;
            if (e.config.contextFilter && !e.config.contextFilter(event)) continue;
            return e;
        }
        return null;
    }

    private handleAwaitingArgsState(event: KeyboardEvent): void {
        const key = event.key;

        if (key >= '0' && key <= '9') {
            event.preventDefault();
            this.currentArgs += key;
            this.updateStateIndicator();
            this.resetTimeout();
            if (this.immediateExecution) {
                this.schedulePreviewExecution();
            }
        } else if (key === 'Enter' || key === ' ') {
            event.preventDefault();
            this.executeCurrentCommand();
        } else if (key === 'Backspace') {
            event.preventDefault();
            this.currentArgs = this.currentArgs.slice(0, -1);
            this.updateStateIndicator();
            this.resetTimeout();
            if (this.immediateExecution) {
                this.cancelPreviewExecution();
                if (this.currentArgs.length > 0) {
                    this.schedulePreviewExecution();
                }
            }
        }
    }

    private executeCurrentCommand(): void {
        if (this.current && this.currentArgs) {
            this.executeShortcut(this.current.config, this.currentArgs);
        }
        this.resetState();
    }

    private executeShortcut(shortcut: ShortcutConfig, args?: string): void {
        try {
            shortcut.handler(args);
        } catch (error) {
            console.error('Error executing shortcut:', error);
        }
    }

    private schedulePreviewExecution(): void {
        this.cancelPreviewExecution();
        this.previewTimeoutId = window.setTimeout(() => {
            this.executePreview();
        }, this.previewDelay);
    }

    private cancelPreviewExecution(): void {
        if (this.previewTimeoutId) {
            window.clearTimeout(this.previewTimeoutId);
            this.previewTimeoutId = null;
        }
        if (this.isPreviewActive) {
            this.cancelCurrentPreview();
        }
    }

    private executePreview(): void {
        const shortcut = this.current?.config;
        if (shortcut && this.currentArgs) {
            try {
                (shortcut.previewHandler ?? shortcut.handler)(this.currentArgs);
                this.isPreviewActive = true;
            } catch (error) {
                console.error('Error executing preview:', error);
            }
        }
    }

    private cancelCurrentPreview(): void {
        if (this.isPreviewActive) {
            const shortcut = this.current?.config;
            if (shortcut?.cancelHandler) {
                try {
                    shortcut.cancelHandler();
                } catch (error) {
                    console.error('Error canceling preview:', error);
                }
            }
            this.isPreviewActive = false;
        }
    }

    private resetState(): void {
        const wasNormal = this.state === KeyboardState.NORMAL;
        this.state = KeyboardState.NORMAL;
        this.clearTimeout();
        this.cancelPreviewExecution();
        this.current = null;
        this.currentArgs = '';
        this.updateStateIndicator();
        this.hideHelp();
        if (!wasNormal) this.onStateChange?.(this.state);
    }

    private startTimeout(): void {
        this.timeoutId = window.setTimeout(() => {
            this.resetState();
        }, this.timeout);
    }

    private resetTimeout(): void {
        this.clearTimeout();
        this.startTimeout();
    }

    private clearTimeout(): void {
        if (this.timeoutId) {
            window.clearTimeout(this.timeoutId);
            this.timeoutId = null;
        }
    }

    private updateStateIndicator(): void {
        this.indicator?.remove();
        this.indicator = null;
        if (this.state === KeyboardState.NORMAL || !this.current) return;

        const doc = this.doc;
        injectStyle(doc);
        const indicator = el(doc, 'div', 'tsappkit-keys-indicator');
        indicator.id = 'keyboard-state-indicator';
        indicator.setAttribute('role', 'status');
        const line = el(doc, 'div');
        line.append(el(doc, 'kbd', undefined, comboLabel(this.current.config.key)), ' ', doc.createTextNode(this.currentArgs || '_'));
        indicator.append(line, el(doc, 'div', undefined, this.current.config.description));
        doc.body.appendChild(indicator);
        this.indicator = indicator;
    }

    /**
     * Shows the help in `doc`, the page's document by default, or hides it when it is showing there.
     * Help showing in another document moves to `doc`.
     */
    public toggleHelp(doc: Document = document): void {
        const showing = this.helpOverlay?.ownerDocument;
        this.hideHelp();
        if (showing === doc) return;
        this.doc = doc;
        injectStyle(doc);
        const overlay = el(doc, 'div', 'tsappkit-keys-help');
        overlay.id = 'keyboard-help-overlay';
        overlay.setAttribute('role', 'dialog');
        overlay.setAttribute('aria-modal', 'true');
        overlay.setAttribute('aria-label', this.helpTitle);
        overlay.addEventListener('click', (e) => {
            if (e.target === overlay) this.hideHelp();
        });
        this.helpOverlay = overlay;
        this.renderHelp();
        const host = (this.helpContainer && doc.querySelector(this.helpContainer)) || doc.body;
        host.appendChild(overlay);
        overlay.querySelector<HTMLElement>('.tsappkit-keys-close')?.focus();
    }

    private renderHelp(): void {
        const overlay = this.helpOverlay;
        if (!overlay) return;
        const doc = overlay.ownerDocument;
        const panel = el(doc, 'div', 'tsappkit-keys-panel');
        const head = el(doc, 'div', 'tsappkit-keys-head');
        const close = el(doc, 'button', 'tsappkit-keys-close', '×');
        close.type = 'button';
        close.setAttribute('aria-label', 'Close');
        close.addEventListener('click', () => this.hideHelp());
        head.append(el(doc, 'h2', undefined, this.helpTitle), close);
        panel.append(head);

        const categories = new Map<string, ShortcutConfig[]>();
        for (const { config } of this.entries) {
            const c = config.category || 'General';
            categories.set(c, [...(categories.get(c) ?? []), config]);
        }
        for (const [category, shortcuts] of categories) {
            panel.append(el(doc, 'h3', undefined, category));
            for (const s of shortcuts) {
                // A row whose shortcut runs alone is a button, so a reader with no keyboard can run it
                // from the list. A listOnly key or one that waits for a number is text.
                const runs = !s.listOnly && !s.requiresArgs;
                const row = el(doc, runs ? 'button' : 'div', 'tsappkit-keys-row');
                row.append(el(doc, 'span', undefined, s.description), el(doc, 'kbd', undefined, comboLabel(s.key) + (s.requiresArgs ? ' <number>' : '')));
                // A popout's button is its own window's HTMLButtonElement, so instanceof can't test it.
                if (runs) {
                    (row as HTMLButtonElement).type = 'button';
                    row.addEventListener('click', () => {
                        this.hideHelp();
                        this.executeShortcut(s);
                    });
                }
                panel.append(row);
            }
        }
        const closeKeys = this.helpKey ? `Esc or ${this.helpKey}` : 'Esc';
        panel.append(el(doc, 'p', 'tsappkit-keys-foot', `${closeKeys} closes this list.`));
        overlay.replaceChildren(panel);
    }

    private hideHelp(): void {
        if (this.helpOverlay) {
            this.helpOverlay.remove();
            this.helpOverlay = null;
        }
    }

    /** Removes the manager's listener, its indicator and its help. */
    public destroy(): void {
        for (const doc of this.docs) doc.removeEventListener('keydown', this.onKeydown);
        this.docs.clear();
        this.cancelPreviewExecution();
        this.resetState();
        this.hideHelp();
    }

    public getState(): KeyboardState {
        return this.state;
    }

    public getCurrentCommand(): string {
        return this.current?.config.key ?? '';
    }

    public getCurrentArgs(): string {
        return this.currentArgs;
    }
}
