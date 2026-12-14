// Comments on notebook cells and their lines, once a notebook is rendered.
//
// The gist page renders the threads placed on a notebook's cells into a
// .cell-threads element right after the notebook, one .cell-thread per cell,
// keyed by data-cell-id, so they show below the notebook until it is rendered
// and if it can't be. A thread on lines of a cell carries them as
// data-line-start and data-line-end. Each thread moves into the file's
// comment margin, level with its cell or first line, or under its cell on
// narrow screens.
//
// The lines of each code cell get numbers, which select a line when clicked
// and a range when shift-clicked, as in code files. When the page offers it
// (#cell-comment-template), hovering a line shows a button in the margin to
// comment on it, or on the selection it is in, and hovering the rest of a cell
// shows one to comment on the cell. Every cell also gets its own button, shown
// on narrow screens and to the keyboard, which comments on the selection when
// the cell has one. Line numbers take Enter and Space as clicks.
//
// Cell ids come from notebook JSON that any user can store, so they are only
// ever compared as strings, never put into a selector.

import htmx from 'htmx.org';
import { follow, hashedThread, marginFor, openComposer, postWithoutReload, type CommentMargin } from './gist-margin';

type Cell = { id: string; element: HTMLElement; lines: HTMLElement[]; control: HTMLElement | null };
type LineRange = { cell: Cell; start: number; end: number };

let selection: LineRange | null = null;
let anchorLine: { cell: Cell; line: number } | null = null;

export function mountCellComments(notebook: HTMLElement) {
    const cells = new Map<string, Cell>();
    for (const element of Array.from(notebook.children) as HTMLElement[]) {
        const id = element.dataset.cellId;
        if (id !== undefined && !cells.has(id)) cells.set(id, { id, element, lines: numberLines(element), control: null });
    }

    const margin = marginFor(notebook);
    mountThreads(notebook, cells, margin);
    addCommentButtons(notebook, cells, margin);
    margin?.layout();
    scrollToHash(notebook);
}

// numberLines splits the highlighted code of a code cell into numbered lines,
// counted as the server counts them, and returns them. Only the renderer's
// own code block is split: markup a notebook carries is never matched.
function numberLines(element: HTMLElement): HTMLElement[] {
    const code = element.querySelector<HTMLElement>(':scope > .jupyter-cell.code-cell > pre > code');
    if (!code) return [];

    const lines = splitLines(code).map((content, index) => {
        const line = document.createElement('span');
        line.className = 'cell-line';
        const number = document.createElement('span');
        number.className = 'cell-line-num';
        number.tabIndex = 0;
        number.setAttribute('role', 'button');
        number.textContent = String(index + 1);
        const text = document.createElement('span');
        text.className = 'cell-line-code';
        text.append(content);
        line.append(number, text);
        return line;
    });
    code.replaceChildren(...lines);
    return lines;
}

// splitLines cuts the nodes highlight.js made of a source at its line breaks,
// repeating on each line the elements a break falls inside. It moves text and
// copies elements without parsing any markup. A line break that ends the
// source starts no further line.
function splitLines(code: HTMLElement): DocumentFragment[] {
    const lines: DocumentFragment[] = [];
    let line = document.createDocumentFragment();
    // the copies, on the current line, of the elements being walked
    let open: Element[] = [];
    const parent = (): Node => open[open.length - 1] ?? line;

    const walk = (node: Node, ancestors: Element[]) => {
        for (const child of Array.from(node.childNodes)) {
            if (child instanceof Element) {
                const copy = child.cloneNode(false) as Element;
                parent().appendChild(copy);
                open.push(copy);
                walk(child, [...ancestors, child]);
                open.pop();
            } else if (child.nodeType === Node.TEXT_NODE) {
                (child.textContent ?? '').split(/\r\n|\r|\n/).forEach((part, index) => {
                    if (index > 0) {
                        lines.push(line);
                        line = document.createDocumentFragment();
                        open = [];
                        for (const ancestor of ancestors) {
                            const copy = ancestor.cloneNode(false) as Element;
                            parent().appendChild(copy);
                            open.push(copy);
                        }
                    }
                    if (part !== '') parent().appendChild(document.createTextNode(part));
                });
            }
        }
    };
    walk(code, []);
    if ((line.textContent ?? '') !== '') lines.push(line);
    return lines;
}

function rangeLines(range: LineRange): HTMLElement[] {
    return range.cell.lines.slice(range.start - 1, range.end);
}

function mountThreads(notebook: HTMLElement, cells: Map<string, Cell>, margin: CommentMargin | null) {
    const threads = notebook.nextElementSibling;
    if (!(threads instanceof HTMLElement) || !threads.classList.contains('cell-threads')) return;

    for (const cellThreads of Array.from(threads.children) as HTMLElement[]) {
        const cell = cells.get(cellThreads.dataset.cellId ?? '');
        if (!cell) continue;
        cellThreads.classList.add('mt-3');
        cell.element.appendChild(cellThreads);
        for (const thread of Array.from(cellThreads.children) as HTMLElement[]) {
            addThread(cell, cellThreads, thread, margin);
        }
    }
    // threads whose cell the browser did not render stay below the notebook
    if (threads.children.length === 0) threads.remove();
}

function addCommentButtons(notebook: HTMLElement, cells: Map<string, Cell>, margin: CommentMargin | null) {
    const template = document.getElementById('cell-comment-template') as HTMLTemplateElement | null;
    if (!template) return;
    const fileName = notebook.dataset.filename ?? '';
    const cellLabel = template.content.querySelector('.cell-comment-label')?.textContent?.trim() ?? '';
    const linesLabel = (template.content.firstElementChild as HTMLElement).dataset.linesLabel ?? '';

    for (const cell of cells.values()) {
        cell.control = cellControl(template, fileName, cell, margin);
        cell.element.appendChild(cell.control);
        // htmx saw the template, not the clone, so its preview button needs binding
        htmx.process(cell.control);

        cell.lines.forEach((line, index) => {
            const number = line.querySelector<HTMLElement>('.cell-line-num')!;
            number.addEventListener('click', (event) => select(cell, index + 1, event.shiftKey));
            number.addEventListener('keydown', (event) => {
                if (event.key !== 'Enter' && event.key !== ' ') return;
                event.preventDefault();
                select(cell, index + 1, event.shiftKey);
            });
        });
        if (!margin) continue;

        cell.element.addEventListener('mouseover', (event) => {
            const target = event.target as Element;
            const line = target.closest<HTMLElement>('.cell-line');
            const index = line ? cell.lines.indexOf(line) + 1 : 0;
            if (index === 0) {
                // The pointer crosses the edge of the code on its way from a
                // line to the button, which must stay where it is meanwhile.
                const buttonAt = margin.buttonTarget;
                const onLine = buttonAt !== null && cell.lines.includes(buttonAt);
                if (onLine && !target.closest('.jupyter-output')) return;
                const comment = () => openComposer(margin, template, fields(fileName, cell), cell.element, [cell.element]);
                margin.showButton(cell.element, cellLabel, comment);
                return;
            }
            const inSelection = selection?.cell === cell && index >= selection.start && index <= selection.end;
            const range = inSelection ? selection! : { cell, start: index, end: index };
            const lines = rangeLines(range);
            const comment = () => openComposer(margin, template, fields(fileName, cell, range), lines[0], lines);
            margin.showButton(lines[0], linesLabel, comment);
        });
    }
}

// addThread puts thread, on cell or lines of it, in the margin, or in the
// cell's container of threads, cellThreads, on narrow screens.
function addThread(cell: Cell, cellThreads: HTMLElement, thread: HTMLElement, margin: CommentMargin | null) {
    if (!margin) return;
    const start = Number(thread.dataset.lineStart ?? 0);
    const end = Number(thread.dataset.lineEnd ?? 0);
    const lines = start > 0 ? rangeLines({ cell, start, end }) : [];
    margin.add({
        element: thread,
        anchor: lines[0] ?? cell.element,
        highlight: lines.length > 0 ? lines : [cell.element],
        home: () => cellThreads.appendChild(thread),
    });
}

// threadsOf returns the container of the threads on cell, made if it has none.
function threadsOf(cell: Cell): HTMLElement {
    const existing = cell.element.querySelector<HTMLElement>(':scope > .cell-thread');
    if (existing) return existing;
    const cellThreads = document.createElement('div');
    cellThreads.className = 'cell-thread space-y-3 mt-3';
    cellThreads.dataset.cellId = cell.id;
    if (cell.control) cell.control.before(cellThreads);
    else cell.element.appendChild(cellThreads);
    return cellThreads;
}

function fields(fileName: string, cell: Cell, range?: LineRange): Record<string, string> {
    return {
        file_name: fileName,
        cell_id: cell.id,
        line_start: range ? String(range.start) : '',
        line_end: range ? String(range.end) : '',
    };
}

// cellControl returns the button and form to comment on a cell, shown on
// narrow screens. The thread the form starts goes under the cell.
function cellControl(template: HTMLTemplateElement, fileName: string, cell: Cell, margin: CommentMargin | null): HTMLElement {
    const control = template.content.firstElementChild!.cloneNode(true) as HTMLElement;
    for (const [name, value] of Object.entries(fields(fileName, cell))) {
        control.querySelector<HTMLInputElement>(`input[name="${name}"]`)!.value = value;
    }

    const open = control.querySelector<HTMLElement>('.cell-comment-open')!;
    const form = control.querySelector<HTMLFormElement>('form')!;
    open.addEventListener('click', () => {
        open.setAttribute('hidden', '');
        form.removeAttribute('hidden');
        form.querySelector('textarea')?.focus();
    });
    const close = () => {
        form.setAttribute('hidden', '');
        open.removeAttribute('hidden');
    };
    control.querySelector('.cell-comment-cancel')!.addEventListener('click', close);
    postWithoutReload(form, (thread) => {
        const cellThreads = threadsOf(cell);
        cellThreads.appendChild(thread);
        addThread(cell, cellThreads, thread, margin);
        form.querySelector<HTMLTextAreaElement>('textarea[name="content"]')!.value = '';
        close();
        follow(thread);
    });
    return control;
}

// select selects line of cell, or with extend the range from the line last
// selected in the same cell to it.
function select(cell: Cell, line: number, extend: boolean) {
    const range =
        extend && anchorLine?.cell === cell
            ? { cell, start: Math.min(anchorLine.line, line), end: Math.max(anchorLine.line, line) }
            : { cell, start: line, end: line };
    if (!extend || anchorLine?.cell !== cell) anchorLine = { cell, line };

    if (selection) {
        rangeLines(selection).forEach((el) => el.classList.remove('selected'));
        setControlRange(selection.cell, null);
    }
    selection = range;
    rangeLines(range).forEach((el) => el.classList.add('selected'));
    setControlRange(cell, range);
}

// setControlRange points the narrow-screen control of cell at range, or back
// at the whole cell.
function setControlRange(cell: Cell, range: LineRange | null) {
    if (!cell.control) return;
    const input = (name: string) => cell.control!.querySelector<HTMLInputElement>(`input[name="${name}"]`)!;
    input('line_start').value = range ? String(range.start) : '';
    input('line_end').value = range ? String(range.end) : '';
    const template = document.getElementById('cell-comment-template') as HTMLTemplateElement | null;
    const labels = template?.content.firstElementChild as HTMLElement | undefined;
    const label = cell.control.querySelector('.cell-comment-label');
    if (label && labels) {
        label.textContent = range
            ? (labels.dataset.linesLabel ?? '')
            : (template!.content.querySelector('.cell-comment-label')?.textContent?.trim() ?? '');
    }
}

// The browser scrolled to the hash before the threads existed.
function scrollToHash(notebook: HTMLElement) {
    const target = hashedThread();
    if (target && notebook.closest('.commentable')?.contains(target)) target.scrollIntoView({ block: 'center' });
}
