// Line selection, permalinks and line comments for gist file views.
//
// Each line-number cell has id="file-<slug>-<n>". Clicking a number highlights
// that line and writes the hash #file-<slug>-<n> to the URL; shift-clicking
// another number of the same file extends the selection to a range, written
// as #file-<slug>-<n>-<m>. Loading or navigating to such a hash scrolls to and
// highlights the lines. When the page offers it (#line-comment-template), a
// selection also gets a button in the file's comment margin to comment on the
// selected lines, or on narrow screens a row under them. The threads on lines
// move into the margin, level with their first line, and back into their rows
// on narrow screens.

import htmx from 'htmx.org';
import { follow, hashedThread, marginFor, openComposer, postWithoutReload, type CommentMargin } from './gist-margin';

type Selection = { table: HTMLTableElement; prefix: string; start: number; end: number };

let anchorCell: HTMLElement | null = null;
// the margin showing the button to comment on the selection
let buttonMargin: CommentMargin | null = null;

// splitLineId splits "file-<slug>-<n>" into "file-<slug>" and n.
function splitLineId(id: string): { prefix: string; line: number } | null {
    const match = /^(.*)-(\d+)$/.exec(id);
    return match ? { prefix: match[1], line: Number(match[2]) } : null;
}

function lineCell(prefix: string, line: number): HTMLElement | null {
    const cell = document.getElementById(prefix + '-' + line);
    return cell && cell.classList.contains('line-num') ? cell : null;
}

function selectionBetween(first: HTMLElement, last: HTMLElement): Selection | null {
    const table = first.closest<HTMLTableElement>('table.table-code');
    const a = splitLineId(first.id);
    const b = splitLineId(last.id);
    if (!table || !a || !b || a.prefix !== b.prefix || last.closest('table.table-code') !== table) return null;
    return { table, prefix: a.prefix, start: Math.min(a.line, b.line), end: Math.max(a.line, b.line) };
}

function selectionFromHash(): Selection | null {
    if (!location.hash.startsWith('#file-')) return null;
    const id = location.hash.slice(1);

    const single = document.getElementById(id);
    if (single && single.classList.contains('line-num')) return selectionBetween(single, single);

    // #file-<slug>-<n>-<m>: the cell of line n has id "file-<slug>-<n>"
    const end = splitLineId(id);
    if (!end) return null;
    const first = document.getElementById(end.prefix);
    const start = splitLineId(end.prefix);
    if (!first || !first.classList.contains('line-num') || !start) return null;
    const last = lineCell(start.prefix, end.line);
    return last ? selectionBetween(first, last) : null;
}

function selectionHash(selection: Selection): string {
    const first = selection.prefix + '-' + selection.start;
    return '#' + (selection.start === selection.end ? first : first + '-' + selection.end);
}

function clearSelection() {
    document.querySelectorAll('.table-code .selected').forEach((el) => el.classList.remove('selected'));
}

function show(selection: Selection) {
    clearSelection();
    for (let line = selection.start; line <= selection.end; line++) {
        lineCell(selection.prefix, line)?.nextElementSibling?.classList.add('selected');
    }
    const margin = marginFor(selection.table);
    if (margin?.isWide) showCommentButton(selection);
    else showCommentRow(selection);
}

function selectedCells(selection: Selection): HTMLElement[] {
    const cells: HTMLElement[] = [];
    for (let line = selection.start; line <= selection.end; line++) {
        const code = lineCell(selection.prefix, line)?.nextElementSibling;
        if (code instanceof HTMLElement) cells.push(code);
    }
    return cells;
}

// showCommentButton puts the button to comment on the selection in the
// margin, level with its first line.
function showCommentButton(selection: Selection) {
    const template = document.getElementById('line-comment-template') as HTMLTemplateElement | null;
    const firstRow = lineCell(selection.prefix, selection.start)?.closest('tr');
    const margin = marginFor(selection.table);
    if (!template || !firstRow || !margin) return;
    if (buttonMargin !== margin) buttonMargin?.hideButton();
    buttonMargin = margin;

    document.querySelectorAll<HTMLTableRowElement>('tr.line-comment').forEach((row) => {
        if (!row.querySelector<HTMLTextAreaElement>('textarea[name="content"]')?.value.trim()) row.remove();
    });
    const label = template.content.querySelector('.line-comment-open')?.textContent?.trim() ?? '';
    const fields = {
        file_name: selection.table.dataset.filename ?? '',
        line_start: String(selection.start),
        line_end: String(selection.end),
    };
    margin.showButton(firstRow, label, () => openComposer(margin, template, fields, firstRow, selectedCells(selection)), true);
}

// mountLineThreads moves the threads on each file's lines into its margin, and
// reports whether it moved any. A thread is moved once: initGistLines runs
// again after every htmx swap, including a comment preview.
function mountLineThreads(): boolean {
    let mounted = false;
    document.querySelectorAll<HTMLTableElement>('.commentable table.table-code').forEach((table) => {
        const margin = marginFor(table);
        const prefix = 'file-' + (table.dataset.filenameSlug ?? '');
        if (!margin) return;
        table.querySelectorAll<HTMLElement>('.line-thread-item:not([data-mounted])').forEach((thread) => {
            thread.dataset.mounted = '';
            const start = Number(thread.dataset.lineStart);
            const end = Number(thread.dataset.lineEnd);
            const firstRow = lineCell(prefix, start)?.closest('tr');
            if (!firstRow) return;
            const marker = document.createComment('');
            thread.before(marker);
            margin.add({
                element: thread,
                anchor: firstRow,
                highlight: selectedCells({ table, prefix, start, end }),
                home: () => marker.after(thread),
            });
            mounted = true;
        });
        margin.layout();
    });
    return mounted;
}

// The browser scrolled to the hash before the threads moved.
function scrollToThread() {
    const target = hashedThread();
    if (target?.closest('.comment-margin')) target.scrollIntoView({ block: 'center' });
}

// showCommentRow puts the row to comment on the selection under its last line,
// after the comments already there. A row whose form holds a draft moves to
// the new selection with its draft. The thread the form starts takes the row.
function showCommentRow(selection: Selection) {
    const template = document.getElementById('line-comment-template') as HTMLTemplateElement | null;
    const endRow = lineCell(selection.prefix, selection.end)?.closest('tr');
    if (!template || !endRow) return;

    const existing = document.querySelector<HTMLTableRowElement>('tr.line-comment');
    const draft = existing?.querySelector<HTMLTextAreaElement>('textarea[name="content"]');
    const keepsDraft = existing !== null && draft != null && draft.value.trim() !== '';
    if (existing && !keepsDraft) existing.remove();
    const row = keepsDraft ? existing : (template.content.firstElementChild!.cloneNode(true) as HTMLTableRowElement);

    const field = (name: string) => row.querySelector<HTMLInputElement>(`input[name="${name}"]`)!;
    field('file_name').value = selection.table.dataset.filename ?? '';
    field('line_start').value = String(selection.start);
    field('line_end').value = String(selection.end);

    let after: Element = endRow;
    while (after.nextElementSibling?.classList.contains('line-thread')) after = after.nextElementSibling;
    after.after(row);

    if (keepsDraft) return;
    const form = row.querySelector('form')!;
    postWithoutReload(form, (thread) => {
        // the thread takes the place of the form and the button that opened it
        form.parentElement!.replaceChildren(thread);
        row.classList.replace('line-comment', 'line-thread');
        mountLineThreads();
        follow(thread);
    });
    // htmx saw the template, not the clone, so its preview button needs binding
    htmx.process(row);
}

function highlightFromHash() {
    const selection = selectionFromHash();
    if (!selection) return;
    show(selection);
    lineCell(selection.prefix, selection.start)?.scrollIntoView({ block: 'center' });
}

export function initGistLines() {
    anchorCell = null;
    const mounted = mountLineThreads();
    highlightFromHash();
    if (mounted) scrollToThread();

    const w = window as unknown as { __gistLinesBound?: boolean };
    if (w.__gistLinesBound) return; // delegated handlers are global; bind once
    w.__gistLinesBound = true;

    document.addEventListener('click', (e) => {
        const target = e.target as HTMLElement;

        const commentRow = target.closest<HTMLTableRowElement>('tr.line-comment');
        if (commentRow && target.closest('.line-comment-open')) {
            commentRow.querySelector('.line-comment-open')!.setAttribute('hidden', '');
            commentRow.querySelector('form')!.removeAttribute('hidden');
            commentRow.querySelector('textarea')?.focus();
            return;
        }
        if (commentRow && target.closest('.line-comment-cancel')) {
            commentRow.remove();
            return;
        }

        const numCell = target.closest<HTMLElement>('.table-code td.line-num[id]');
        if (!numCell) return;
        const selection = e.shiftKey && anchorCell ? selectionBetween(anchorCell, numCell) : null;
        if (!selection) anchorCell = numCell;
        const shown = selection ?? selectionBetween(numCell, numCell);
        if (!shown) return;
        show(shown);
        history.replaceState(null, '', location.pathname + location.search + selectionHash(shown));
    });

    // shift-clicking a number would also extend the browser's own text selection
    document.addEventListener('mousedown', (e) => {
        if (e.shiftKey && (e.target as HTMLElement).closest('.table-code td.line-num[id]')) e.preventDefault();
    });

    window.addEventListener('hashchange', highlightFromHash);
}
