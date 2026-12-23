import { useId } from 'react';
import { Button, Input, Space, Typography } from '@douyinfe/semi-ui';
import { IconDelete, IconPlus } from '@douyinfe/semi-icons';
import { useT } from '../../../lib/i18n';
import { MASKED_HEADER } from '../lib/channel-headers';
import { Hint } from './common';

export default function ChannelHeaders({ rows, errors, onChange, canWrite, disabled }) {
    const t = useT();
    const id = useId();
    const edit = (row, changes) => onChange(rows.map(item => item === row ? { ...item, ...changes } : item));
    const add = () => onChange([...rows, { id: (rows.at(-1)?.id ?? -1) + 1, name: '', value: '' }]);
    return (
        <div className="settings-channel-headers" role="group" aria-labelledby={id}>
            <Space wrap>
                <Typography.Text strong id={id}>{t('settingsProbe.customHeaders')}</Typography.Text>
                {canWrite && (
                    <Button className="settings-header-add" size="small" icon={<IconPlus />} disabled={disabled} onClick={add}>
                        {t('settingsProbe.headerAdd')}
                    </Button>
                )}
            </Space>
            <Hint>{t('settingsProbe.headersHelp')}</Hint>
            {rows.map((row, index) => {
                const error = errors[index];
                const errorId = `${id}-error-${row.id}`;
                return (
                    <div className="settings-header-row" key={row.id}>
                        <Input
                            className="settings-header-name"
                            aria-label={t('settingsProbe.headerName')}
                            placeholder={t('settingsProbe.headerName')}
                            aria-invalid={!!error?.name}
                            aria-describedby={error?.name ? errorId : undefined}
                            validateStatus={error?.name ? 'error' : 'default'}
                            autoComplete="off"
                            spellCheck={false}
                            value={row.name}
                            readOnly={disabled}
                            onChange={name => edit(row, { name })}
                        />
                        <Input
                            className="settings-header-value"
                            aria-label={t('settingsProbe.headerValue')}
                            placeholder={t('settingsProbe.headerValue')}
                            aria-invalid={!!error?.value}
                            aria-describedby={error?.value ? errorId : undefined}
                            validateStatus={error?.value ? 'error' : 'default'}
                            mode="password"
                            autoComplete="new-password"
                            spellCheck={false}
                            value={row.value}
                            readOnly={disabled}
                            onFocus={event => { if (row.value === MASKED_HEADER) event.target.select(); }}
                            onChange={value => edit(row, { value })}
                        />
                        {canWrite && (
                            <Button
                                className="settings-header-remove"
                                type="danger"
                                theme="borderless"
                                icon={<IconDelete />}
                                aria-label={t('settingsProbe.headerRemove')}
                                title={t('settingsProbe.headerRemove')}
                                disabled={disabled}
                                onClick={() => onChange(rows.filter(item => item !== row))}
                            />
                        )}
                        {error && (
                            <Typography.Text type="danger" size="small" id={errorId} className="settings-header-error" role="alert">
                                {error.name || error.value}
                            </Typography.Text>
                        )}
                    </div>
                );
            })}
        </div>
    );
}
