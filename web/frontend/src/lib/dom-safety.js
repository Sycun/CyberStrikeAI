/**
 * Guard against browser built-in page translation (Chrome/Edge <font> wrapping,
 * Firefox text node merging) or extensions rewriting the DOM, which can make
 * React's reconciliation call removeChild / insertBefore and throw NotFoundError,
 * unmounting the entire app into a blank page.
 */
export function installDomMutationSafety() {
    if (typeof Node === 'undefined' || Node.prototype.__csaiDomSafe) return;
    const nativeRemoveChild = Node.prototype.removeChild;
    const nativeInsertBefore = Node.prototype.insertBefore;

    Node.prototype.removeChild = function removeChildSafe(child) {
        if (child && child.parentNode !== this) {
            if (child.parentNode && this.contains(child)) {
                let parent = child.parentNode;
                nativeRemoveChild.call(parent, child);
                while (parent && parent !== this && parent.nodeName === 'FONT' && !parent.childNodes.length) {
                    const upper = parent.parentNode;
                    if (upper) nativeRemoveChild.call(upper, parent);
                    parent = upper;
                }
                return child;
            }
            return child;
        }
        return nativeRemoveChild.call(this, child);
    };

    Node.prototype.insertBefore = function insertBeforeSafe(newNode, referenceNode) {
        if (referenceNode && referenceNode.parentNode !== this) {
            if (this.contains(referenceNode)) {
                let anchor = referenceNode;
                while (anchor.parentNode && anchor.parentNode !== this) {
                    anchor = anchor.parentNode;
                }
                if (anchor.parentNode === this) {
                    return nativeInsertBefore.call(this, newNode, anchor);
                }
            }
            return this.appendChild(newNode);
        }
        return nativeInsertBefore.call(this, newNode, referenceNode);
    };

    Object.defineProperty(Node.prototype, '__csaiDomSafe', { value: true });
}
