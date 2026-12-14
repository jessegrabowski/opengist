// The comment margin beside a gist file, as in a document editor.
//
// The gist page wraps each file that takes comments in a .commentable element
// holding the file's <article> and an empty .comment-margin. On wide screens
// the threads on the file, and the form for a new comment, move into the
// margin, each level with what it is on, and are pushed down where they would
// overlap. On narrow screens the threads go back where the page rendered
// them, and the margin, holding only a form, sits below the file.
//
// hx-boost swaps the page body without reloading this module, so state kept
// here is dropped once its elements leave the document.

import htmx from 'htmx.org';

const wide = window.matchMedia('(min-width: 1024px)');
const gap = 12;

type Item = {
    element: HTMLElement;
    // the element the item sits level with, and the elements it is on
    anchor: HTMLElement;
    highlight: HTMLElement[];
    // home puts the item back where the page rendered it, for narrow screens.
    // An item without one stays in the margin.
    home?: () => void;
    // a floating item, a draft, sits level with what it is on, over the items
    // stacked there
    floating?: boolean;
};

const margins = new Map<HTMLElement, CommentMargin>();

function pruneMargins() {
    for (const [row, margin] of margins) {
        if (row.isConnected) continue;
        margin.dispose();
        margins.delete(row);
    }
}

wide.addEventListener('change', () => {
    pruneMargins();
    margins.forEach((margin) => margin.relocate());
});

// A comment deleted through htmx takes its thread with it when it started the
// thread. Otherwise the server sends what is left of the thread.
document.addEventListener('htmx:afterRequest', (event) => {
    const { elt, successful, xhr } = (event as CustomEvent<{ elt: Element; successful: boolean; xhr: XMLHttpRequest }>).detail;
    if (!(elt instanceof HTMLFormElement) || !elt.hasAttribute('data-comment-delete')) return;
    if (!successful || xhr.getResponseHeader('HX-Redirect')) return;
    const thread = elt.closest<HTMLElement>('.comment-thread');
    if (!thread) return;
    if (xhr.responseText.trim() !== '') {
        htmx.swap(thread, xhr.responseText, { swapStyle: 'outerHTML' });
        return;
    }

    // a thread on lines or a cell is wrapped, and may be a margin item
    const item = thread.closest<HTMLElement>('.line-thread-item, .cell-thread-item') ?? thread;
    const row = item.closest('tr.line-thread');
    const margin = marginFor(item);
    // remove leaves alone an element the margin does not hold
    margin?.remove(item);
    item.remove();
    // on narrow screens a row of threads on a line shows even when empty
    if (row && !margin?.isWide && !row.querySelector('.line-thread-item')) row.remove();
});

// A button with data-draft opens or closes the form it names, a reply or an
// edit, which is lifted level with the code while open. _hyperscript shows or
// hides the form first, in the button's own handler.
document.addEventListener('click', (event) => {
    const toggle = (event.target as Element).closest<HTMLElement>('[data-draft]');
    const form = toggle && document.getElementById(toggle.dataset.draft ?? '');
    if (!(form instanceof HTMLFormElement)) return;
    setTimeout(() => {
        const margin = marginFor(form);
        if (form.classList.contains('hidden')) {
            margin?.drop(form);
            return;
        }
        margin?.lift(form);
        reveal(form);
    });
});

// A reply or an edit posted through htmx comes back in its thread, where the
// page follows it.
document.addEventListener('htmx:beforeSwap', (event) => {
    // the event's own elt is the swap target, the thread
    const elt = (event as CustomEvent<{ requestConfig: { elt: Element } }>).detail.requestConfig.elt;
    const match = elt instanceof HTMLFormElement && /^comment-(reply|edit)-(\d+)$/.exec(elt.id);
    const threadId = match && elt.closest('.comment-thread')?.id;
    if (!match || !threadId) return;
    requestAnimationFrame(() => {
        const thread = document.getElementById(threadId);
        const replies = thread?.querySelectorAll<HTMLElement>('.comment-reply');
        const landed = match[1] === 'edit' ? document.getElementById(`comment-${match[2]}`) : replies?.[replies.length - 1];
        if (landed) follow(landed);
    });
});

// reveal scrolls as little as shows the draft form, and puts the cursor in it.
function reveal(form: HTMLFormElement) {
    form.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
    form.querySelector<HTMLTextAreaElement>('textarea[name="content"]')?.focus({ preventScroll: true });
}

// hashedThread returns the thread or comment the page's hash names, if any.
export function hashedThread(): HTMLElement | null {
    if (!location.hash.startsWith('#comment-') && !location.hash.startsWith('#thread-')) return null;
    return document.getElementById(location.hash.slice(1));
}

// follow scrolls as little as shows element, once the margin has placed it.
export function follow(element: HTMLElement) {
    requestAnimationFrame(() => requestAnimationFrame(() => element.scrollIntoView({ block: 'nearest', behavior: 'smooth' })));
}

// marginFor returns the margin of the file that element is in, or null when the
// file takes no comments.
export function marginFor(element: Element): CommentMargin | null {
    pruneMargins();
    const row = element.closest<HTMLElement>('.commentable');
    const column = row?.querySelector<HTMLElement>(':scope > .comment-margin');
    if (!row || !column) return null;
    let margin = margins.get(row);
    if (!margin) {
        margin = new CommentMargin(row, column);
        margins.set(row, margin);
    }
    return margin;
}

export class CommentMargin {
    private readonly row: HTMLElement;
    private readonly column: HTMLElement;
    private items: Item[] = [];
    private button: HTMLButtonElement | null = null;
    private buttonAnchor: HTMLElement | null = null;
    private scheduled = false;
    private highlighted: Item | null = null;
    // the reply or edit form shown level with the code, over the margin
    private lifted: HTMLElement | null = null;
    private readonly resizes = new ResizeObserver(() => this.schedule());

    constructor(row: HTMLElement, column: HTMLElement) {
        this.row = row;
        this.column = column;
        this.resizes.observe(row.querySelector('article') ?? row);
        this.row.addEventListener('mouseleave', () => {
            if (this.button?.dataset.sticky !== 'true') this.hideButton();
        });
        // hovering an item in the margin shows what it is on
        this.column.addEventListener('mouseover', (event) => {
            const target = event.target as Node;
            this.highlight(this.items.find((item) => item.element.contains(target)) ?? null);
        });
        this.column.addEventListener('mouseleave', () => this.highlight(null));
        this.layout();
    }

    get isWide(): boolean {
        return wide.matches;
    }

    // add places item in the margin, or at its home on narrow screens. An
    // element the margin already holds is left where it is.
    add(item: Item) {
        if (this.items.some((held) => held.element === item.element)) return;
        this.items.push(item);
        this.resizes.observe(item.element);
        this.place(item);
        this.schedule();
    }

    remove(element: HTMLElement) {
        const item = this.items.find((candidate) => candidate.element === element);
        if (!item) return;
        this.items = this.items.filter((candidate) => candidate !== item);
        this.resizes.unobserve(element);
        if (this.highlighted === item) this.highlight(null);
        element.remove();
        this.schedule();
    }

    relocate() {
        this.items.forEach((item) => this.place(item));
        if (!this.isWide) this.hideButton();
        if (!this.isWide && this.lifted) this.drop(this.lifted);
        this.layout();
    }

    // lift puts form, open in a thread the margin holds, level with what the
    // thread is on, over the items there. It stays in its thread.
    lift(form: HTMLElement) {
        if (!this.isWide || !this.items.some((item) => item.element.contains(form))) return;
        if (this.lifted && this.lifted !== form) this.drop(this.lifted);
        form.classList.add('margin-draft', 'margin-lifted');
        this.lifted = form;
        this.layout();
    }

    // drop puts a lifted form back in the flow of its thread.
    drop(form: HTMLElement) {
        if (this.lifted !== form) return;
        form.classList.remove('margin-draft', 'margin-lifted');
        form.style.top = '';
        this.lifted = null;
        this.schedule();
    }

    dispose() {
        this.resizes.disconnect();
    }

    // showButton puts the button to add a comment level with anchor. A sticky
    // button stays when the pointer leaves the file.
    showButton(anchor: HTMLElement, label: string, onClick: () => void, sticky = false) {
        if (!this.isWide) return;
        if (!this.button) {
            const template = document.getElementById('margin-comment-button') as HTMLTemplateElement | null;
            if (!template) return;
            this.button = template.content.firstElementChild!.cloneNode(true) as HTMLButtonElement;
            this.column.appendChild(this.button);
        }
        this.button.setAttribute('aria-label', label);
        this.button.title = label;
        this.button.dataset.sticky = String(sticky);
        this.button.onclick = onClick;
        this.button.hidden = false;
        this.buttonAnchor = anchor;
        this.positionButton();
    }

    // buttonTarget is the element the button is shown level with, if it is shown.
    get buttonTarget(): HTMLElement | null {
        return this.button && !this.button.hidden ? this.buttonAnchor : null;
    }

    hideButton() {
        if (this.button) this.button.hidden = true;
        this.buttonAnchor = null;
    }

    // layout stacks the items of the margin in the order of what they are on,
    // each level with it unless the item above reaches down past it.
    layout() {
        this.row.classList.toggle('margin-active', this.isWide);
        if (!this.isWide) {
            this.column.style.minHeight = '';
            return;
        }

        if (this.lifted && (!this.lifted.isConnected || this.lifted.classList.contains('hidden'))) this.drop(this.lifted);

        const top = this.column.getBoundingClientRect().top;
        // every position and height is read before any is written, so the
        // browser lays the page out once
        const placed = this.items
            .filter((item) => item.element.parentElement === this.column && item.anchor.isConnected)
            .map((item) => ({ item, wanted: item.anchor.getBoundingClientRect().top - top, height: item.element.offsetHeight }))
            .sort((a, b) => a.wanted - b.wanted);
        const liftedHeight = this.lifted?.offsetHeight ?? 0;

        let next = 0;
        let bottom = 0;
        for (const { item, wanted, height } of placed) {
            const y = item.floating ? wanted : Math.max(wanted, next);
            item.element.style.top = `${y}px`;
            bottom = Math.max(bottom, y + height + gap);
            if (item.floating) continue;
            next = y + height + gap;
            if (this.lifted && item.element.contains(this.lifted)) {
                // placed relative to its thread, which the stack may push down
                this.lifted.style.top = `${wanted - y}px`;
                bottom = Math.max(bottom, wanted + liftedHeight + gap);
            }
        }
        this.column.style.minHeight = `${bottom}px`;
        this.positionButton();
    }

    private highlight(item: Item | null) {
        if (item === this.highlighted) return;
        this.highlighted?.highlight.forEach((el) => el.classList.remove('comment-target'));
        item?.highlight.forEach((el) => el.classList.add('comment-target'));
        this.highlighted = item;
    }

    private place(item: Item) {
        const inMargin = this.isWide || !item.home;
        item.element.classList.toggle('margin-item', inMargin);
        if (inMargin) {
            if (item.element.parentElement !== this.column) this.column.appendChild(item.element);
        } else {
            item.element.style.top = '';
            item.home!();
        }
    }

    private schedule() {
        if (this.scheduled) return;
        this.scheduled = true;
        requestAnimationFrame(() => {
            this.scheduled = false;
            this.layout();
        });
    }

    private positionButton() {
        if (!this.button || !this.buttonAnchor) return;
        const top = this.buttonAnchor.getBoundingClientRect().top - this.column.getBoundingClientRect().top;
        this.button.style.top = `${top}px`;
    }
}

// postWithoutReload makes htmx post form, and passes the thread the server
// responds with to place, once htmx and _hyperscript have bound its controls.
// A form the server refuses is loaded as a page, which shows the error. Call it
// before htmx processes the form.
export function postWithoutReload(form: HTMLFormElement, place: (thread: HTMLElement) => void) {
    form.setAttribute('hx-post', form.getAttribute('action') ?? '');
    form.setAttribute('hx-swap', 'none');
    form.addEventListener('htmx:afterRequest', (event) => {
        const { elt, successful, xhr } = (event as CustomEvent<{ elt: Element; successful: boolean; xhr: XMLHttpRequest }>).detail;
        // the preview button inside the form sends requests of its own
        if (elt !== form || !successful || xhr.getResponseHeader('HX-Redirect')) return;
        const holder = document.createElement('div');
        form.after(holder);
        htmx.swap(holder, xhr.responseText, { swapStyle: 'innerHTML' });
        const thread = holder.firstElementChild as HTMLElement;
        holder.replaceWith(thread);
        place(thread);
    });
}

// The form for a new comment open in a margin, if any.
let composer: { form: HTMLFormElement; margin: CommentMargin } | null = null;

// openComposer opens a new form of template in the margin, level with anchor
// over the threads there, with the hidden fields set. It replaces the form
// already open on the page, and takes over the text written in it. The thread
// the form starts takes its place among them, where the page follows it.
export function openComposer(
    margin: CommentMargin,
    template: HTMLTemplateElement,
    fields: Record<string, string>,
    anchor: HTMLElement,
    highlight: HTMLElement[],
) {
    if (composer && !composer.form.isConnected) composer = null;
    const draft = composer?.form.querySelector<HTMLTextAreaElement>('textarea[name="content"]')?.value ?? '';
    if (composer) composer.margin.remove(composer.form);

    const form = template.content.querySelector('form')!.cloneNode(true) as HTMLFormElement;
    form.removeAttribute('hidden');
    form.classList.add('margin-draft');
    for (const [name, value] of Object.entries(fields)) {
        const input = form.querySelector<HTMLInputElement>(`input[name="${name}"]`);
        if (input) input.value = value;
    }
    const content = form.querySelector<HTMLTextAreaElement>('textarea[name="content"]');
    if (content) content.value = draft;
    const close = () => {
        margin.remove(form);
        if (composer?.form === form) composer = null;
    };
    form.querySelector('[data-comment-cancel]')?.addEventListener('click', close);
    postWithoutReload(form, (thread) => {
        close();
        margin.add({ element: thread, anchor, highlight });
        follow(thread);
    });
    // htmx saw the template, not the clone, so its preview button needs binding
    htmx.process(form);

    composer = { form, margin };
    margin.hideButton();
    margin.add({ element: form, anchor, highlight, floating: true });
    margin.layout();
    reveal(form);
}
