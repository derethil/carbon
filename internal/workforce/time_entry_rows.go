package workforce

// Workforce does not put entry IDs or the closed action menu's items in the DOM.
// Walk the committed tree rather than reading props from the fiber cached on a DOM node.
const committedTimeRows = `
	const committedTable = list => {
		const fiberKey = Object.keys(list).find(key => key.startsWith('__reactFiber$'));
		let root = list[fiberKey];
		while (root?.return) root = root.return;
		const pending = [root?.stateNode?.current];
		while (pending.length) {
			const fiber = pending.pop();
			if (!fiber) continue;
			if (fiber.stateNode === list) return fiber;
			pending.push(fiber.sibling, fiber.child);
		}
		throw new Error('Could not read the current Workforce time entry table');
	};
	const offersDelete = props => typeof props?.onSelect === 'function' && [props.children].flat().some(item =>
		item?.props?.value === 'delete' && !item.props.disabled && item.props['aria-disabled'] !== 'true');
	const committedRows = list => {
		const records = new Map();
		const pending = [[committedTable(list).child, null, false]];
		while (pending.length) {
			const [fiber, parentRecord, parentOffersDelete] = pending.pop();
			if (!fiber) continue;
			if (fiber.sibling) pending.push([fiber.sibling, parentRecord, parentOffersDelete]);
			const entry = fiber.memoizedProps?.timesheet;
			const record = entry?.id && fiber.key === String(entry.id) + '-time-details-row'
				? {entry, button: null} : parentRecord;
			const canDelete = (record === parentRecord && parentOffersDelete) || offersDelete(fiber.memoizedProps);
			if (record) {
				const node = fiber.stateNode;
				if (node?.matches?.('tbody tr') && node.closest('table') === list) records.set(node, record);
				if (canDelete && node?.matches?.('button[data-testid="chevron-down-icon-control"][aria-haspopup="menu"]')) {
					record.button = node;
				}
			}
			if (fiber.child) pending.push([fiber.child, record, canDelete]);
		}
		return records;
	};
`
