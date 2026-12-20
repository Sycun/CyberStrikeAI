/**
 * WebShell file browsing helpers: parse `ls -la` / Windows `dir` output and handle path joining.
 * Parsing rules match parseWebshellListItems in legacy web/static/js/webshell.js.
 */

const MONTH_INDEX = {
    Jan: 0, Feb: 1, Mar: 2, Apr: 3, May: 4, Jun: 5,
    Jul: 6, Aug: 7, Sep: 8, Oct: 9, Nov: 10, Dec: 11
};

function normalizeMtime(month, day, timeOrYear) {
    if (!month || !day || !timeOrYear) return '';
    const token = String(timeOrYear).trim();
    if (/^\d{4}$/.test(token)) return `${token} ${month} ${day}`;
    const now = new Date();
    let year = now.getFullYear();
    if (/^\d{1,2}:\d{2}$/.test(token)) {
        const monthIdx = MONTH_INDEX[month];
        const dayNum = parseInt(day, 10);
        if (monthIdx != null && !Number.isNaN(dayNum)) {
            const inferred = new Date(year, monthIdx, dayNum);
            if (inferred.getTime() > now.getTime()) year -= 1;
        }
        return `${year} ${month} ${day} ${token}`;
    }
    return `${month} ${day} ${token}`;
}

function modeToType(mode) {
    if (!mode) return '';
    const head = mode.charAt(0);
    const map = { d: 'dir', '-': 'file', l: 'link', c: 'char', b: 'block', s: 'socket', p: 'pipe' };
    return map[head] || head;
}

function parseWindowsEntry(line) {
    const match = String(line || '').match(
        /^(\d{4}[/-]\d{1,2}[/-]\d{1,2})\s+(\d{1,2}:\d{2})(?:\s*(AM|PM))?\s+(<[^>]+>|[\d,]+)\s+(.+?)\s*$/i
    );
    if (!match) return null;
    const kind = (match[4] || '').trim();
    const name = (match[5] || '').trim();
    if (!name || name === '.' || name === '..') return null;
    const isDir = /^<(dir|junction|symlinkd)>$/i.test(kind);
    return {
        name,
        isDir,
        size: isDir ? '' : kind.replace(/,/g, ''),
        mtime: `${match[1]} ${match[2]}${match[3] ? ` ${match[3].toUpperCase()}` : ''}`.trim(),
        mode: isDir ? 'd' : '-',
        owner: '',
        group: '',
        type: isDir ? 'dir' : 'file'
    };
}

// Also skip localized Chinese Windows dir headers and summary lines (encoded as \u escapes).
const SKIP_LINE = [
    /^(total|\u603b\u8ba1)\s+\d+$/i,
    /^(\u9a71\u52a8\u5668|\u5377\u7684\u5e8f\u5217\u53f7\u662f|volume in drive|volume serial number is|directory of)/i,
    /^[A-Za-z]:\\.*\s+\u7684\u76ee\u5f55$/i,
    /^\d+\s+(\u4e2a\u6587\u4ef6|file\(s\))\s+[\d,]+\s+(\u5b57\u8282|bytes?)$/i,
    /^\d+\s+(\u4e2a\u76ee\u5f55|dir\(s\))\s+[\d,]+\s+(\u53ef\u7528\u5b57\u8282|bytes free)$/i,
    /^[^>\n]*>\s*dir(?:\s|$)/i
];

/** Parse raw directory listing output into an array of file entries. */
export function parseListing(rawOutput) {
    const lines = String(rawOutput || '').split(/\n/).filter(line => line.trim());
    const items = [];
    for (const line of lines) {
        const trimmed = line.trim();
        if (SKIP_LINE.some(pattern => pattern.test(trimmed))) continue;

        const unix = line.match(/^(\S+)\s+(\d+)\s+(\S+)\s+(\S+)\s+(\d+)\s+([A-Za-z]{3})\s+(\d{1,2})\s+(\S+)\s+(.+)$/);
        if (unix) {
            const name = (unix[9] || '').trim();
            if (name === '.' || name === '..') continue;
            items.push({
                name,
                isDir: unix[1].startsWith('d'),
                size: unix[5],
                mode: unix[1],
                mtime: normalizeMtime(unix[6], unix[7], unix[8]),
                owner: unix[3],
                group: unix[4],
                type: modeToType(unix[1]),
                line
            });
            continue;
        }

        const win = parseWindowsEntry(line);
        if (win) {
            items.push({ ...win, line });
            continue;
        }

        if (!/^[bcdlps-][rwxStTs-]{9}[+.@]?\s/.test(line)) continue;
        const parts = trimmed.split(/\s+/);
        const name = (parts.length >= 9 ? parts.slice(8).join(' ') : parts[parts.length - 1] || '').trim();
        if (!name || name === '.' || name === '..') continue;
        items.push({
            name,
            isDir: line.startsWith('d'),
            size: parts[4] || '',
            mode: parts[0] || '',
            owner: parts[2] || '',
            group: parts[3] || '',
            mtime: parts[5] && /^[A-Za-z]{3}$/.test(parts[5]) ? normalizeMtime(parts[5], parts[6], parts[7]) : '',
            type: modeToType(parts[0]),
            line
        });
    }
    return items;
}

/** Normalize a path: collapse duplicate slashes, trim trailing slashes, and fall back to "." when empty. */
export function normalizePath(input) {
    let value = String(input ?? '').trim();
    if (!value) return '.';
    value = value.replace(/\\/g, '/').replace(/\/{2,}/g, '/');
    if (value.length > 1) value = value.replace(/\/+$/, '');
    // Windows drive roots (C: / C:/) keep the trailing slash to avoid degenerating into a relative drive
    if (/^[A-Za-z]:$/.test(value)) return `${value}/`;
    return value || '.';
}

export function joinPath(base, name) {
    const dir = normalizePath(base);
    if (!name) return dir;
    if (name.startsWith('/') || /^[A-Za-z]:/.test(name)) return normalizePath(name);
    if (dir === '.') return normalizePath(name);
    if (dir === '/') return normalizePath(`/${name}`);
    return normalizePath(`${dir}/${name}`);
}

export function parentPath(input) {
    const dir = normalizePath(input);
    if (dir === '.' || dir === '/') return dir;
    if (/^[A-Za-z]:\/$/.test(dir)) return dir;
    const idx = dir.lastIndexOf('/');
    if (idx < 0) return '.';
    if (idx === 0) return '/';
    const head = dir.slice(0, idx);
    return /^[A-Za-z]:$/.test(head) ? `${head}/` : head;
}

/** Breadcrumb segments: return [{label, path}] with the root as the first segment. */
export function pathSegments(input) {
    const dir = normalizePath(input);
    const drive = /^[A-Za-z]:/.test(dir);
    const absolute = !drive && dir.startsWith('/');
    const body = drive ? dir.replace(/^[A-Za-z]:\/?/, '') : dir.replace(/^\//, '');
    const parts = dir === '.' || dir === '/' || !body ? [] : body.split('/');
    const rootLabel = drive ? dir.slice(0, 2) + '/' : absolute ? '/' : '.';
    const rootPath = drive ? `${dir.slice(0, 2)}/` : absolute ? '/' : '.';
    const segments = [{ label: rootLabel, path: rootPath }];
    parts.forEach((part, index) => {
        const prefix = parts.slice(0, index + 1).join('/');
        segments.push({ label: part, path: drive ? `${dir.slice(0, 2)}/${prefix}` : absolute ? `/${prefix}` : prefix });
    });
    return segments;
}
