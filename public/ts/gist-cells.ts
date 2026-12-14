// Comments on notebook cells, once a notebook is rendered.
//
// The gist page renders the threads placed on a notebook's cells into a
// .cell-threads element right after the notebook, one .cell-thread per cell,
// keyed by data-cell-id, so they show below the notebook until it is rendered
// and if it can't be. Each thread moves under the cell with that id. When
// the page offers it (#cell-comment-template), every cell with an id also gets
// a button to comment on it.
//
// Cell ids come from notebook JSON that any user can store, so they are only
// ever compared as strings, never put into a selector.

import htmx from 'htmx.org';

export function mountCellComments(notebook: HTMLElement) {
    const cells = new Map<string, HTMLElement>();
    for (const cell of Array.from(notebook.children) as HTMLElement[]) {
        const id = cell.dataset.cellId;
        if (id !== undefined && !cells.has(id)) cells.set(id, cell);
    }

    mountThreads(notebook, cells);
    addCommentButtons(notebook, cells);
    scrollToHash(notebook);
}

function mountThreads(notebook: HTMLElement, cells: Map<string, HTMLElement>) {
    const threads = notebook.nextElementSibling;
    if (!(threads instanceof HTMLElement) || !threads.classList.contains('cell-threads')) return;

    for (const thread of Array.from(threads.children) as HTMLElement[]) {
        const cell = cells.get(thread.dataset.cellId ?? '');
        if (!cell) continue;
        thread.classList.add('mt-3');
        cell.appendChild(thread);
    }
    // threads whose cell the browser did not render stay below the notebook
    if (threads.children.length === 0) threads.remove();
}

function addCommentButtons(notebook: HTMLElement, cells: Map<string, HTMLElement>) {
    const template = document.getElementById('cell-comment-template') as HTMLTemplateElement | null;
    if (!template) return;

    for (const [id, cell] of cells) {
        const control = template.content.firstElementChild!.cloneNode(true) as HTMLElement;
        const field = (name: string) => control.querySelector<HTMLInputElement>(`input[name="${name}"]`)!;
        field('file_name').value = notebook.dataset.filename ?? '';
        field('cell_id').value = id;

        const open = control.querySelector<HTMLElement>('.cell-comment-open')!;
        const form = control.querySelector<HTMLFormElement>('form')!;
        open.addEventListener('click', () => {
            open.setAttribute('hidden', '');
            form.removeAttribute('hidden');
            form.querySelector('textarea')?.focus();
        });
        control.querySelector('.cell-comment-cancel')!.addEventListener('click', () => {
            form.setAttribute('hidden', '');
            open.removeAttribute('hidden');
        });

        cell.appendChild(control);
        // htmx saw the template, not the clone, so its preview button needs binding
        htmx.process(control);
    }
}

// The browser scrolled to the hash before the threads existed.
function scrollToHash(notebook: HTMLElement) {
    if (!location.hash.startsWith('#comment-') && !location.hash.startsWith('#thread-')) return;
    const target = document.getElementById(location.hash.slice(1));
    if (target && notebook.contains(target)) target.scrollIntoView({ block: 'center' });
}
