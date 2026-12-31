/** 待审批停靠区：把内联审批卡堆在发送区上方，随流式事件与轮询刷新。 */
import { Button, Typography } from '@douyinfe/semi-ui';
import { IconRefresh } from '@douyinfe/semi-icons';
import HitlCard from './HitlCard';
import { useT } from '../../lib/i18n';
import { AnimatePresence, DURATION, SPRING_PANEL, motion } from '../../lib/motion';

const { Text } = Typography;

export default function HitlDock({ items, busyId, readOnly, onRefresh, onDecide, onDismiss }) {
    const t = useT();
    const list = Array.isArray(items) ? items : [];
    if (!list.length) return null;
    return (
        <motion.div
            className="chat-hitl-dock"
            initial={{ opacity: 0, y: 8 }}
            animate={{ opacity: 1, y: 0 }}
            transition={SPRING_PANEL}
        >
            <div className="chat-hitl-dock-head">
                <Text strong>{t('chat.pendingApprovals', { count: list.length }, `待审批 ${list.length}`)}</Text>
                <Button size="small" theme="borderless" icon={<IconRefresh />} onClick={onRefresh} />
            </div>
            <AnimatePresence initial={false}>
                {list.map(item => {
                    const key = item.id || item.interruptId;
                    return (
                        <motion.div
                            key={key}
                            layout="position"
                            initial={{ opacity: 0, y: 6, scale: 0.99 }}
                            animate={{ opacity: 1, y: 0, scale: 1 }}
                            exit={{ opacity: 0, scale: 0.97, transition: { duration: DURATION.fast } }}
                            transition={SPRING_PANEL}
                        >
                            <HitlCard
                                item={item}
                                readOnly={readOnly}
                                busy={busyId === String(key)}
                                onApprove={(data, comment) => onDecide(data, 'approve', comment)}
                                onReject={(data, comment) => onDecide(data, 'reject', comment)}
                                onDismiss={onDismiss}
                            />
                        </motion.div>
                    );
                })}
            </AnimatePresence>
        </motion.div>
    );
}
