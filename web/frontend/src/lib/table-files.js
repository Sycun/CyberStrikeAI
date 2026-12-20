import { translate } from './messages.js';

export async function writeWorkbook(filename, sheets) {
    const { utils, writeFile } = await import('xlsx');
    const workbook = utils.book_new();
    for (const [name, matrix] of sheets) {
        utils.book_append_sheet(workbook, utils.aoa_to_sheet(matrix), name);
    }
    writeFile(workbook, filename);
}

export async function readAssetSheet(file, maxRows) {
    const { read, utils } = await import('xlsx');
    const book = read(await file.arrayBuffer(), { type: 'array', sheetRows: maxRows + 2 });
    const name = book.SheetNames.find(key => /^(assets?|\u8d44\u4ea7)$/i.test(key.trim())) || book.SheetNames[0];
    if (!name) throw new Error(translate('common.noSheet'));
    const sheet = book.Sheets[name];
    const range = utils.decode_range(sheet['!fullref'] || sheet['!ref'] || 'A1');
    if (range.e.r - range.s.r > maxRows) throw new Error(translate('common.tooManyRows', { count: maxRows }));
    return utils.sheet_to_csv(sheet, { blankrows: false });
}

export function matrixToCsv(matrix) {
    return '\uFEFF' + matrix.map(row => row.map(value => {
        const raw = String(value ?? '');
        const text = typeof value === 'string' && /^\s*[=+@-]/.test(raw) ? "'" + raw : raw;
        return /[",\r\n]/.test(text) ? '"' + text.replaceAll('"', '""') + '"' : text;
    }).join(',')).join('\r\n');
}

/** Trigger a browser download (creates only a temporary <a> element, without querying the DOM). */
export function downloadTextFile(filename, content, mime = 'text/csv;charset=utf-8') {
    const blob = new Blob([content], { type: mime });
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement('a');
    anchor.href = url;
    anchor.download = filename;
    document.body.appendChild(anchor);
    anchor.click();
    anchor.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
}
