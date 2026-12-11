// Line selection, permalinks and line comments for gist file views.
//
// Each line-number cell has id="file-<slug>-<n>". Clicking a number highlights
// that line and writes the hash #file-<slug>-<n> to the URL; shift-clicking
// another number of the same file extends the selection to a range, written
// as #file-<slug>-<n>-<m>. Loading or navigating to such a hash scrolls to and
// highlights the lines. When the page offers it (#line-comment-template), a
// selection also gets a row under it to comment on the selected lines.

import htmx from 'htmx.org';

type Selection = { table: HTMLTableElement; prefix: string; start: number; end: number };

let anchorCell: HTMLElement | null = null;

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
    showCommentRow(selection);
}

// showCommentRow puts the row to comment on the selection under its last line,
// after the comments already there. A row whose form holds a draft moves to
// the new selection with its draft.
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

    // htmx saw the template, not the clone, so its preview button needs binding
    if (!keepsDraft) htmx.process(row);
}

function highlightFromHash() {
    const selection = selectionFromHash();
    if (!selection) return;
    show(selection);
    lineCell(selection.prefix, selection.start)?.scrollIntoView({ block: 'center' });
}

export function initGistLines() {
    anchorCell = null;
    highlightFromHash();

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
