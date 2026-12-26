/**
 * C2 会话文件浏览：通过 ls / download / upload 任务管理远端目录与文件。
 */
import { useCallback, useEffect, useRef, useState } from 'react';
import { Banner, Button, Input, Progress, Space, Typography } from '@douyinfe/semi-ui';
import { IconRefresh, IconUpload } from '@douyinfe/semi-icons';
import { useT } from '../../lib/i18n';
import { DataTable, ErrorBanner, toastError, toastSuccess, toastWarning } from '../../components/ui';
import * as c2 from './components/c2-api';
import { joinRemotePath, normalizeRemotePath, parseC2Listing, remoteParentPath } from './components/c2-ls';

const { Text } = Typography;

const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));

async function waitTask(taskId, onProgress) {
    let delay = 500;
    for (let attempt = 0; attempt < 90; attempt += 1) {
        const payload = await c2.getTask(taskId);
        const task = payload?.task;
        if (!task) return null;
        if (['success', 'failed', 'cancelled'].includes(task.status)) return task;
        onProgress?.(task, attempt);
        await sleep(task.approvalStatus === 'pending' ? 1000 : delay);
        delay = Math.min(Math.round(delay * 1.35), 4000);
    }
    return null;
}

function sessionSupportsUpload(session) {
    if (!session) return { supported: false, reasonKey: 'c2.files.uploadUnsupported' };
    if (session.implantUuid && String(session.implantUuid).startsWith('curl_')) {
        return { supported: false, reasonKey: 'c2.files.uploadCurlBeacon' };
    }
    const transport = String(session.metadata?.transport || '').toLowerCase();
    if (['tcp_beacon', 'http_beacon', 'https_beacon'].includes(transport)) {
        return { supported: true, reasonKey: '' };
    }
    if (transport === 'tcp_reverse' || (session.hostname && String(session.hostname).startsWith('tcp_'))) {
        return { supported: false, reasonKey: 'c2.files.uploadTcpShell' };
    }
    return { supported: true, reasonKey: '' };
}

export default function SessionFiles({ session, canWrite, onTaskCreated }) {
    const t = useT();
    const [path, setPath] = useState('.');
    const [pathInput, setPathInput] = useState('.');
    const [items, setItems] = useState([]);
    const [raw, setRaw] = useState('');
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState(null);
    const [filter, setFilter] = useState('');
    const [uploadState, setUploadState] = useState(null); // { name, percent }
    const alive = useRef(true);
    const autoLoadedRef = useRef('');
    const fileInputRef = useRef(null);

    useEffect(() => {
        alive.current = true;
        return () => { alive.current = false; };
    }, []);

    const load = useCallback(async nextPath => {
        if (!canWrite) {
            toastWarning(t('c2.files.writeRequired', null, '当前账号没有下发任务的权限'));
            return;
        }
        const target = normalizeRemotePath(nextPath ?? path);
        setLoading(true);
        setError(null);
        try {
            const created = await c2.createTask({ session_id: session.id, task_type: 'ls', payload: { path: target } });
            const taskId = created?.task?.id;
            if (!taskId) throw new Error(t('c2.files.failed', null, '列目录失败'));
            onTaskCreated?.();
            const task = await waitTask(taskId);
            if (!alive.current) return;
            if (!task) {
                setError(t('c2.files.timeout', null, '加载文件超时'));
                return;
            }
            if (task.status !== 'success') {
                setError(task.error || t('c2.files.failed', null, '列目录失败'));
                setItems([]);
                setRaw(task.resultText || '');
                return;
            }
            setRaw(task.resultText || '');
            setItems(parseC2Listing(task.resultText || ''));
            setPath(target);
            setPathInput(target);
        } catch (err) {
            if (alive.current) setError(err);
        } finally {
            if (alive.current) setLoading(false);
        }
    }, [session.id, path, t, canWrite, onTaskCreated]);

    useEffect(() => {
        setPath('.');
        setPathInput('.');
        setItems([]);
        setRaw('');
        setError(null);
        setUploadState(null);
        if (!canWrite || !session?.id) {
            autoLoadedRef.current = '';
            return;
        }
        const key = `${session.id}:${canWrite}`;
        if (autoLoadedRef.current === key) return;
        autoLoadedRef.current = key;
        load('.');
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [session.id, canWrite]);

    const download = async item => {
        if (!canWrite) {
            toastWarning(t('c2.files.writeRequired', null, '当前账号没有下发任务的权限'));
            return;
        }
        const remote = joinRemotePath(path, item.name);
        try {
            const created = await c2.createTask({ session_id: session.id, task_type: 'download', payload: { path: remote } });
            const taskId = created?.task?.id;
            if (!taskId) throw new Error(t('c2.files.failed', null, '下载失败'));
            onTaskCreated?.();
            const task = await waitTask(taskId);
            if (!task || task.status !== 'success') {
                throw new Error(task?.error || t('c2.files.failed', null, '下载失败'));
            }
            await c2.downloadTaskResult(task.id, item.name);
            toastSuccess(t('c2.files.downloadOk', null, '下载成功'));
        } catch (err) {
            toastError(err, t('c2.files.failed', null, '下载失败'));
        }
    };

    const uploadCap = sessionSupportsUpload(session);

    const openUploadPicker = () => {
        if (!canWrite) {
            toastWarning(t('c2.files.writeRequired', null, '当前账号没有下发任务的权限'));
            return;
        }
        if (!uploadCap.supported) {
            toastWarning(t(uploadCap.reasonKey, null, '当前会话不支持文件上传'));
            return;
        }
        if (uploadState) return;
        fileInputRef.current?.click();
    };

    const onFilePicked = async event => {
        const file = event.target?.files?.[0];
        if (event.target) event.target.value = '';
        if (!file || !session?.id) return;
        const remotePath = joinRemotePath(path, file.name);
        setUploadState({ name: file.name, percent: 15 });
        try {
            const form = new FormData();
            form.append('session_id', session.id);
            form.append('remote_path', remotePath);
            form.append('file', file);
            const uploaded = await c2.uploadImplantFile(form);
            const fileId = uploaded?.file_id;
            if (!fileId) throw new Error(t('c2.files.failed', null, '上传失败'));
            if (!alive.current) return;
            setUploadState({ name: file.name, percent: 55 });

            const created = await c2.createTask({
                session_id: session.id,
                task_type: 'upload',
                payload: { remote_path: remotePath, file_id: fileId }
            });
            onTaskCreated?.();
            const taskId = created?.task?.id;
            if (!taskId) {
                toastSuccess(t('c2.files.uploadQueued', null, '上传任务已入队'));
                setUploadState(null);
                return;
            }
            if (created?.task?.approvalStatus === 'pending') {
                toastWarning(t('c2.files.uploadPendingApproval', null, '上传任务待人机协同审批'));
            }
            const task = await waitTask(taskId, (cur, attempt) => {
                if (!alive.current) return;
                const pct = cur.approvalStatus === 'pending'
                    ? 60
                    : Math.min(95, 60 + Math.floor(attempt / 2));
                setUploadState({ name: file.name, percent: pct });
            });
            if (!alive.current) return;
            if (!task) throw new Error(t('c2.files.timeout', null, '加载文件超时'));
            if (task.status !== 'success') {
                throw new Error(task.error || task.resultText || t('c2.files.failed', null, '上传失败'));
            }
            setUploadState({ name: file.name, percent: 100 });
            toastSuccess(t('c2.files.uploadOk', null, '上传成功'));
            setTimeout(() => { if (alive.current) setUploadState(null); }, 400);
            load(path);
        } catch (err) {
            if (alive.current) setUploadState(null);
            toastError(err, t('c2.files.failed', null, '上传失败'));
        }
    };

    const visible = items.filter(item => {
        const keyword = filter.trim().toLowerCase();
        return !keyword || item.name.toLowerCase().includes(keyword);
    });

    const columns = [
        {
            title: t('c2.files.colName', null, '名称'),
            dataIndex: 'name',
            render: (name, item) => (
                <button
                    type="button"
                    className={`c2-file-name ${item.isDir ? 'is-dir' : ''}`}
                    onClick={() => (item.isDir ? load(joinRemotePath(path, name)) : download(item))}
                >
                    {name}{item.isDir ? '/' : ''}
                </button>
            )
        },
        { title: t('c2.files.colSize', null, '大小'), dataIndex: 'size', width: 120 },
        { title: t('c2.files.colMode', null, '权限'), dataIndex: 'mode', width: 160 },
        {
            title: t('c2.files.colActions', null, '操作'),
            dataIndex: 'actions',
            width: 160,
            render: (_, item) => (
                item.isDir
                    ? <Button size="small" theme="borderless" onClick={() => load(joinRemotePath(path, item.name))}>{t('c2.files.open', null, '打开')}</Button>
                    : <Button size="small" theme="borderless" disabled={!canWrite} onClick={() => download(item)}>{t('c2.files.download', null, '下载')}</Button>
            )
        }
    ];

    return (
        <div className="c2-files">
            <div className="c2-files-toolbar">
                <Space spacing={8} wrap>
                    <Button size="small" onClick={() => load(remoteParentPath(path))}>{t('c2.files.parent', null, '上级目录')}</Button>
                    <Button size="small" icon={<IconRefresh />} loading={loading} onClick={() => load(path)}>{t('c2.files.refresh', null, '刷新')}</Button>
                    <Button
                        size="small"
                        icon={<IconUpload />}
                        loading={Boolean(uploadState)}
                        disabled={!canWrite || !uploadCap.supported}
                        title={uploadCap.supported ? t('c2.files.upload', null, '上传') : t(uploadCap.reasonKey, null, '当前会话不支持上传')}
                        onClick={openUploadPicker}
                    >
                        {t('c2.files.upload', null, '上传')}
                    </Button>
                    <input
                        ref={fileInputRef}
                        type="file"
                        style={{ display: 'none' }}
                        onChange={onFilePicked}
                    />
                    <Input
                        size="small"
                        value={pathInput}
                        onChange={setPathInput}
                        onEnterPress={() => load(pathInput)}
                        className="c2-files-path"
                    />
                    <Button size="small" onClick={() => load(pathInput)}>{t('c2.files.go', null, '跳转')}</Button>
                    <Input
                        size="small"
                        value={filter}
                        onChange={setFilter}
                        placeholder={t('c2.files.filter', null, '过滤名称')}
                        className="c2-files-filter"
                    />
                </Space>
            </div>
            {!uploadCap.supported && uploadCap.reasonKey && (
                <Banner
                    fullMode={false}
                    type="info"
                    bordered
                    closeIcon={null}
                    description={t(uploadCap.reasonKey, null, '当前会话不支持上传')}
                />
            )}
            {uploadState && (
                <div className="c2-files-upload-progress" role="status" aria-live="polite">
                    <Progress percent={uploadState.percent} showInfo={false} size="small" style={{ flex: 1 }} />
                    <Text size="small" type="secondary">
                        {t('c2.files.uploading', { name: uploadState.name, percent: uploadState.percent }, '正在上传 {{name}} · {{percent}}%')}
                    </Text>
                </div>
            )}
            <Text type="tertiary" size="small">{t('c2.files.currentPath', null, '当前目录')}：{path}</Text>
            <ErrorBanner error={error} onRetry={() => load(path)} />
            {items.length === 0 && raw.trim() && !loading ? (
                <pre className="c2-pre">{raw}</pre>
            ) : (
                <DataTable
                    columns={columns}
                    dataSource={visible}
                    rowKey="name"
                    loading={loading}
                    pagination={{ pageSize: 20 }}
                    emptyText={t('c2.files.emptyDir', null, '空目录')}
                />
            )}
        </div>
    );
}
