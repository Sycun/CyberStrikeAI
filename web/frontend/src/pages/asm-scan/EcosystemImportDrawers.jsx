import { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Banner, Button, Checkbox, Input, Select, Space, Switch, Tag, Typography } from '@douyinfe/semi-ui';
import { IconExternalOpen } from '@douyinfe/semi-icons';
import { useT } from '../../lib/i18n';
import { activeProjectOptions } from '../../lib/project-options';
import { Drawer, KeyValueList, toastError, toastSuccess } from '../../components/ui';
import { asmApi, providerMeta } from './api';

const { Text } = Typography;

const ASSET_TYPE_OPTIONS = [
    { value: 'site', label: '站点 / Web 资产 (site)' },
    { value: 'service', label: '端口服务 (service)' },
    { value: 'ip', label: 'IP 主机与端口详情 (ip)' },
    { value: 'domain', label: '子域名记录 (domain)' }
];

const VULN_TYPE_OPTIONS = [
    { value: 'vulnerability', label: '漏洞发现 (vulnerability)' },
    { value: 'nuclei_result', label: 'Nuclei POC 命中 (nuclei_result)' },
    { value: 'takeover', label: '子域名接管风险 (takeover)' },
    { value: 'fileleak', label: '敏感文件泄露 (fileleak)' },
    { value: 'sensitive', label: '敏感信息暴露 (sensitive)' }
];

const SEVERITY_OPTIONS = [
    { value: 'info', label: '全部等级（含信息提示 Info）' },
    { value: 'low', label: '低危及以上 (Low+)' },
    { value: 'medium', label: '中危及以上 (Medium+)' },
    { value: 'high', label: '高危及以上 (High+)' },
    { value: 'critical', label: '仅严重 (Critical)' }
];

export function ImportAssetsDrawer({ visible, task, projects, itemKeys = [], onCancel, onSuccess }) {
    const t = useT();
    const navigate = useNavigate();
    const [projectId, setProjectId] = useState('');
    const [createCollection, setCreateCollection] = useState(true);
    const [collectionName, setCollectionName] = useState('');
    const [assetTypes, setAssetTypes] = useState(['site', 'service', 'ip', 'domain']);
    const [submitting, setSubmitting] = useState(false);
    const [lastResult, setLastResult] = useState(null);

    useEffect(() => {
        if (!visible || !task) return;
        setLastResult(null);
        setProjectId(task.project_id || '');
        const providerLabel = providerMeta(task.provider).label;
        const title = task.name || task.target || task.id;
        setCollectionName(`ASM · ${providerLabel} · ${title}`);
    }, [visible, task]);

    const projectOptions = activeProjectOptions(projects, t);

    const handleSubmit = async () => {
        if (!task?.id) return;
        setSubmitting(true);
        try {
            const payload = await asmApi.importTaskAssets(task.id, {
                project_id: projectId,
                create_collection: Boolean(projectId && createCollection),
                collection_name: projectId && createCollection ? collectionName.trim() : '',
                asset_types: assetTypes,
                item_keys: itemKeys
            });
            setLastResult(payload);
            toastSuccess(`导入完成：新增 ${payload.created || 0} 条，更新 ${payload.updated || 0} 条`);
            onSuccess?.(payload);
        } catch (err) {
            toastError(err, '导入统一资产库失败');
        } finally {
            setSubmitting(false);
        }
    };

    return (
        <Drawer
            title="导入统一资产库"
            visible={visible}
            onCancel={onCancel}
            width={560}
            confirmLoading={submitting}
            onOk={handleSubmit}
            okText="开始导入资产库"
        >
            {task && (
                <div className="asm-form-stack">
                    <Banner
                        type="info"
                        bordered
                        closeIcon={null}
                        description="将 ASM 任务已本地化的站点、IP、子域名与端口服务自动按 目标+端口+协议 去重合并至平台统一「资产库」，可直接用于后续批量扫描与深度测评。"
                    />
                    <KeyValueList
                        columns={1}
                        items={[
                            { label: '来源任务', value: `${task.name || '未命名任务'} (${task.id})` },
                            { label: 'ASM 平台', value: `${providerMeta(task.provider).label} · ${task.resource_name || ''}` },
                            { label: '扫描目标', value: task.target || '—' },
                            itemKeys.length > 0 ? { label: '勾选范围', value: `仅导入当前勾选的 ${itemKeys.length} 条记录` } : null
                        ]}
                    />

                    <div className="asm-form-field">
                        <Text strong>归属项目（可选）</Text>
                        <Select
                            placeholder="不绑定项目（写入全局/个人资产库）"
                            optionList={projectOptions}
                            value={projectId}
                            onChange={val => setProjectId(val || '')}
                            showClear
                            filter
                            style={{ width: '100%' }}
                        />
                    </div>

                    {projectId && (
                        <div className="asm-subcard">
                            <div className="asm-switch-item">
                                <Text strong>同时创建项目资产集合（供深度测评直接选用）</Text>
                                <Switch checked={createCollection} onChange={setCreateCollection} />
                            </div>
                            {createCollection && (
                                <Input
                                    value={collectionName}
                                    onChange={setCollectionName}
                                    placeholder="输入资产集合名称"
                                />
                            )}
                        </div>
                    )}

                    <div className="asm-form-field">
                        <Text strong>导入数据类型</Text>
                        <Checkbox.Group
                            value={assetTypes}
                            onChange={vals => setAssetTypes(vals)}
                            options={ASSET_TYPE_OPTIONS}
                            direction="vertical"
                        />
                    </div>

                    {lastResult && (
                        <div className="asm-subcard">
                            <Space wrap>
                                <Tag color="green">新增 {lastResult.created || 0}</Tag>
                                <Tag color="blue">更新 {lastResult.updated || 0}</Tag>
                                <Tag color="grey">跳过 {lastResult.skipped || 0}</Tag>
                                {lastResult.collection?.name && <Tag color="purple">集合：{lastResult.collection.name}</Tag>}
                            </Space>
                            <Space>
                                <Button
                                    size="small"
                                    icon={<IconExternalOpen />}
                                    onClick={() => navigate(projectId ? `/asset-library?project_id=${encodeURIComponent(projectId)}` : '/asset-library')}
                                >
                                    前往资产库查看
                                </Button>
                                {projectId && (
                                    <Button
                                        size="small"
                                        type="tertiary"
                                        icon={<IconExternalOpen />}
                                        onClick={() => navigate(`/deep-assessments?project_id=${encodeURIComponent(projectId)}`)}
                                    >
                                        前往深度测评
                                    </Button>
                                )}
                            </Space>
                        </div>
                    )}
                </div>
            )}
        </Drawer>
    );
}

export function ImportVulnerabilitiesDrawer({ visible, task, projects, itemKeys = [], onCancel, onSuccess }) {
    const t = useT();
    const navigate = useNavigate();
    const [projectId, setProjectId] = useState('');
    const [minSeverity, setMinSeverity] = useState('low');
    const [includeExposures, setIncludeExposures] = useState(false);
    const [resultTypes, setResultTypes] = useState(['vulnerability', 'nuclei_result', 'takeover']);
    const [submitting, setSubmitting] = useState(false);
    const [lastResult, setLastResult] = useState(null);

    useEffect(() => {
        if (!visible) return;
        setLastResult(null);
        setProjectId(task?.project_id || '');
    }, [visible, task]);

    const toggleExposures = checked => {
        setIncludeExposures(checked);
        setResultTypes(prev => {
            const set = new Set(prev);
            if (checked) {
                set.add('fileleak');
                set.add('sensitive');
            } else {
                set.delete('fileleak');
                set.delete('sensitive');
            }
            return [...set];
        });
    };

    const projectOptions = activeProjectOptions(projects, t);

    const handleSubmit = async () => {
        if (!task?.id) return;
        setSubmitting(true);
        try {
            const payload = await asmApi.importTaskVulnerabilities(task.id, {
                project_id: projectId,
                min_severity: minSeverity,
                include_exposures: includeExposures,
                result_types: resultTypes,
                item_keys: itemKeys
            });
            setLastResult(payload);
            toastSuccess(`漏洞导入完成：新建 ${payload.created || 0} 条，去重跳过 ${payload.skipped_duplicate || 0} 条`);
            onSuccess?.(payload);
        } catch (err) {
            toastError(err, '导入漏洞管理失败');
        } finally {
            setSubmitting(false);
        }
    };

    return (
        <Drawer
            title="导入漏洞管理（支持复测与深度测评）"
            visible={visible}
            onCancel={onCancel}
            width={560}
            confirmLoading={submitting}
            onOk={handleSubmit}
            okText="开始导入漏洞管理"
        >
            {task && (
                <div className="asm-form-stack">
                    <Banner
                        type="info"
                        bordered
                        closeIcon={null}
                        description="将 ASM 检出的漏洞、Nuclei 命中与子域接管风险按漏洞指纹去重导入「漏洞管理」，导入后可直接发起 Agent 一键复测或纳入项目安全复盘。"
                    />
                    <KeyValueList
                        columns={1}
                        items={[
                            { label: '来源任务', value: `${task.name || '未命名任务'} (${task.id})` },
                            { label: 'ASM 平台', value: `${providerMeta(task.provider).label} · ${task.resource_name || ''}` },
                            itemKeys.length > 0 ? { label: '勾选范围', value: `仅导入当前勾选的 ${itemKeys.length} 条记录` } : null
                        ]}
                    />

                    <div className="asm-form-field">
                        <Text strong>归属项目（可选）</Text>
                        <Select
                            placeholder="不绑定项目"
                            optionList={projectOptions}
                            value={projectId}
                            onChange={val => setProjectId(val || '')}
                            showClear
                            filter
                            style={{ width: '100%' }}
                        />
                    </div>

                    <div className="asm-form-field">
                        <Text strong>最低严重等级筛选</Text>
                        <Select
                            optionList={SEVERITY_OPTIONS}
                            value={minSeverity}
                            onChange={val => setMinSeverity(val || 'info')}
                            style={{ width: '100%' }}
                        />
                    </div>

                    <div className="asm-switch-item">
                        <Text strong>同时包含敏感文件泄露与敏感信息暴露 (fileleak / sensitive)</Text>
                        <Switch checked={includeExposures} onChange={toggleExposures} />
                    </div>

                    <div className="asm-form-field">
                        <Text strong>风险结果来源类别</Text>
                        <Checkbox.Group
                            value={resultTypes}
                            onChange={vals => setResultTypes(vals)}
                            options={VULN_TYPE_OPTIONS}
                            direction="vertical"
                        />
                    </div>

                    {lastResult && (
                        <div className="asm-subcard">
                            <Space wrap>
                                <Tag color="red">新建漏洞 {lastResult.created || 0}</Tag>
                                <Tag color="grey">重复跳过 {lastResult.skipped_duplicate || 0}</Tag>
                                <Tag color="amber">低等级过滤 {lastResult.skipped_severity || 0}</Tag>
                            </Space>
                            <Space>
                                <Button
                                    size="small"
                                    icon={<IconExternalOpen />}
                                    onClick={() => navigate(projectId ? `/vulnerabilities?project_id=${encodeURIComponent(projectId)}` : '/vulnerabilities')}
                                >
                                    前往漏洞管理复测
                                </Button>
                            </Space>
                        </div>
                    )}
                </div>
            )}
        </Drawer>
    );
}
