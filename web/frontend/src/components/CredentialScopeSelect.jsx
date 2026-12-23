/** 凭据适用目标/登录入口多选与分号/逗号自动拆标签组件。 */
import { forwardRef, useImperativeHandle, useMemo, useRef } from 'react';
import { Select, Space, Tag } from '@douyinfe/semi-ui';
import {
    consumeDelimitedScopeInput,
    parseCredentialScopes,
    shouldSplitPastedScopeText
} from '../lib/credential-scope';

export const CredentialScopeSelect = forwardRef(function CredentialScopeSelect(
    {
        value,
        onChange,
        options = [],
        placeholder,
        disabled = false,
        loading = false,
        ariaLabel,
        style,
        className,
        maxTagCount = 6
    },
    ref
) {
    const selectRef = useRef(null);
    const pendingInputRef = useRef('');
    const selectedValues = useMemo(() => parseCredentialScopes(value), [value]);

    const mergedOptions = useMemo(() => {
        const seen = new Set();
        const list = [];
        for (const opt of Array.isArray(options) ? options : []) {
            const val = String(opt?.value ?? '').trim();
            if (!val || seen.has(val)) continue;
            seen.add(val);
            list.push({ value: val, label: opt?.label || val });
        }
        for (const val of selectedValues) {
            if (!seen.has(val)) {
                seen.add(val);
                list.push({ value: val, label: val });
            }
        }
        return list;
    }, [options, selectedValues]);

    const commitTokens = tokens => {
        const merged = parseCredentialScopes([...selectedValues, ...tokens]);
        pendingInputRef.current = '';
        selectRef.current?.clearInput?.();
        onChange?.(merged);
        return merged;
    };

    useImperativeHandle(ref, () => ({
        flush() {
            const pending = String(pendingInputRef.current || '').trim();
            if (!pending) return selectedValues;
            return commitTokens([pending]);
        }
    }), [selectedValues, onChange]);

    const handleChange = next => {
        pendingInputRef.current = '';
        onChange?.(parseCredentialScopes(next));
    };

    const handleSearch = rawInput => {
        const text = String(rawInput ?? '');
        pendingInputRef.current = text;
        const { committed, clear } = consumeDelimitedScopeInput(text);
        if (clear) {
            if (committed.length > 0) {
                commitTokens(committed);
            } else {
                pendingInputRef.current = '';
                selectRef.current?.clearInput?.();
            }
        }
    };

    const handlePaste = event => {
        if (disabled) return;
        const pasted = event.clipboardData?.getData('text') || '';
        if (!shouldSplitPastedScopeText(pasted)) return;
        event.preventDefault();
        const combined = `${pendingInputRef.current || ''}${pasted}`;
        const parsed = parseCredentialScopes(combined);
        if (parsed.length > 0) {
            commitTokens(parsed);
        }
    };

    return (
        <Select
            ref={selectRef}
            multiple
            filter
            allowCreate
            showClear
            defaultActiveFirstOption
            maxTagCount={maxTagCount}
            showRestTagsPopover
            value={selectedValues}
            onChange={handleChange}
            onSearch={handleSearch}
            onClear={() => {
                pendingInputRef.current = '';
                onChange?.([]);
            }}
            optionList={mergedOptions}
            placeholder={placeholder}
            disabled={disabled}
            loading={loading}
            aria-label={ariaLabel}
            className={className}
            style={{ width: '100%', ...style }}
            inputProps={{ onPaste: handlePaste, 'aria-label': ariaLabel }}
        />
    );
});

export function CredentialScopeTags({ scope, scopes, emptyText = '—' }) {
    const list = useMemo(
        () => parseCredentialScopes(Array.isArray(scopes) && scopes.length > 0 ? scopes : scope),
        [scope, scopes]
    );
    if (list.length === 0) return emptyText;
    return (
        <Space wrap spacing={4}>
            {list.map(entry => (
                <Tag key={entry} size="small">{entry}</Tag>
            ))}
        </Space>
    );
}
