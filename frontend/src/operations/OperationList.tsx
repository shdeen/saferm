import {
  Alert,
  Button,
  Group,
  Loader,
  Pagination,
  Select,
  Table,
  Text,
  Tooltip,
  VisuallyHidden,
} from '@mantine/core';
import { ArrowUpDown, FolderOpen, RefreshCw } from 'lucide-react';
import { useEffect, useRef } from 'react';
import type { Action } from '../bridge/operations';
import { OperationRow, formatRowID } from './OperationRow';
import { IconControl } from '../shared/IconControl';
import { appstrings, formatText } from '../shared/text';
import type { useOperationHistory } from './useOperationHistory';

/** Identifies the action to focus and distinguishes successive requests for the same action. */
export type RowFocusRequest = { actionID: number; sequence: number };

/**
 * Supplies the current history page, selection, focus request, and handlers for actions in the
 * list.
 */
type OperationListProps = {
  historyState: ReturnType<typeof useOperationHistory>;
  busy: boolean;
  /** IDs of the actions selected for permanent deletion. */
  selectedIDs: number[];
  /** ID of the action whose review details are disclosed, if any. */
  expandedID: number | undefined;
  /** The row to scroll into view and focus, if any. */
  focusRequest: RowFocusRequest | undefined;
  onSelect: (actionID: number, selected: boolean) => void;
  /** Discloses the details of the action, or hides them when they are disclosed. */
  onToggleDetails: (action: Action) => void;
  onDecision: (action: Action, decision: string) => void;
  onRestore: (action: Action) => void;
  /** Requests permanent deletion of the selected actions’ trash items. */
  onPurgeSelected: () => void;
};

/**
 * Renders a filterable page of operation history with selection and navigation controls. It
 * scrolls the requested action into view and restores focus on refresh until focus moves
 * elsewhere.
 */
export function OperationList(props: OperationListProps) {
  const { historyState, selectedIDs, focusRequest } = props;
  const { history, error, loading } = historyState;
  const intendedRowID = useRef<number | undefined>(undefined);
  const scrolledSequence = useRef(0);

  /**
   * Tracks focus changes that can cancel the request to focus a history action. Returns a
   * function that removes the listener.
   */
  useEffect(function trackFocus() {
    /** Clears the saved action ID when keyboard focus moves outside its history row. */
    function forgetRowOnOtherFocus(event: FocusEvent) {
      if (intendedRowID.current === undefined) return;
      const intendedRow = document.getElementById(formatRowID(intendedRowID.current));
      if (!(event.target instanceof Node) || !intendedRow?.contains(event.target))
        intendedRowID.current = undefined;
    }
    document.addEventListener('focusin', forgetRowOnOtherFocus);
    return function stopTracking() {
      document.removeEventListener('focusin', forgetRowOnOtherFocus);
    };
  }, []);

  useEffect(
    /**
     * Scrolls a newly requested action into view when available and restores its focus after
     * history refreshes.
     */
    function focusIntendedRow() {
      if (focusRequest && focusRequest.sequence !== scrolledSequence.current)
        intendedRowID.current = focusRequest.actionID;
      if (intendedRowID.current === undefined) return;
      const intendedRow = document.getElementById(formatRowID(intendedRowID.current));
      if (!intendedRow) return;
      if (focusRequest && focusRequest.sequence !== scrolledSequence.current) {
        scrolledSequence.current = focusRequest.sequence;
        intendedRow.scrollIntoView({ block: 'center' });
      }
      if (!intendedRow.contains(document.activeElement)) intendedRow.focus();
    },
    [focusRequest, history],
  );

  return (
    <section className="operations-panel">
      <OperationToolbar
        historyState={historyState}
        busy={props.busy}
        selectedCount={selectedIDs.length}
        onPurgeSelected={props.onPurgeSelected}
      />
      {error && (
        <Alert color="red" title={appstrings.refreshFailed} m="md">
          {error}
        </Alert>
      )}
      {loading ? (
        <div className="empty-state" role="status">
          <Loader size="sm" />
          <Text>{appstrings.loading}</Text>
        </div>
      ) : !history?.actions?.length ? (
        <EmptyHistory filtered={Boolean(historyState.statusFilter || historyState.typeFilter)} />
      ) : (
        <div className="operation-scroll">
          <Table className="operation-table" stickyHeader>
            <Table.Thead>
              <Table.Tr>
                <HiddenHeading columnName={appstrings.idLabel} className="id-cell" />
                <Table.Th className="date-cell">{appstrings.created}</Table.Th>
                <HiddenHeading columnName={appstrings.selection} />
                <HiddenHeading columnName={appstrings.typeLabel} />
                <HiddenHeading columnName={appstrings.file} className="item-cell" />
                <Table.Th>{appstrings.requester}</Table.Th>
                <Table.Th>{appstrings.statusLabel}</Table.Th>
                <HiddenHeading columnName={appstrings.actions} />
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {history.actions.map(function renderAction(action) {
                return (
                  <OperationRow
                    key={action.id}
                    action={action}
                    statuses={historyState.statuses}
                    busy={props.busy}
                    selected={selectedIDs.includes(action.id)}
                    expanded={props.expandedID === action.id}
                    onSelect={props.onSelect}
                    onToggleDetails={props.onToggleDetails}
                    onDecision={props.onDecision}
                    onRestore={props.onRestore}
                  />
                );
              })}
            </Table.Tbody>
          </Table>
        </div>
      )}
      <footer className="history-footer">
        <Text size="sm" className="page-range">
          {formatText(appstrings.range, {
            start: history?.total ? (history.page - 1) * history.pageSize + 1 : 0,
            end: history ? Math.min(history.page * history.pageSize, history.total) : 0,
            total: history?.total ?? 0,
          })}
        </Text>
        <div className="page-controls">
          <Select
            aria-label={appstrings.pageSize}
            className="page-size"
            size="xs"
            data={['20', '50', '100']}
            value={String(historyState.pageSize)}
            onChange={function resize(size) {
              historyState.resizePage(Number(size));
            }}
            allowDeselect={false}
          />
          <Pagination.Root
            total={Math.max(1, Math.ceil((history?.total ?? 0) / historyState.pageSize))}
            value={history?.page ?? 1}
            onChange={historyState.setPageNumber}
            size="sm"
          >
            <Group gap={8}>
              <Tooltip label={appstrings.previousPage}>
                <Pagination.Previous aria-label={appstrings.previousPage} />
              </Tooltip>
              <Pagination.Items />
              <Tooltip label={appstrings.nextPage}>
                <Pagination.Next aria-label={appstrings.nextPage} />
              </Tooltip>
            </Group>
          </Pagination.Root>
        </div>
      </footer>
    </section>
  );
}

/** Names a column for assistive technology without showing the name. */
function HiddenHeading({ columnName, className }: { columnName: string; className?: string }) {
  return (
    <Table.Th className={className}>
      <VisuallyHidden>{columnName}</VisuallyHidden>
    </Table.Th>
  );
}

/**
 * Renders history filters, counts, and the refresh button. A selection adds the command to
 * permanently delete the selected trash items.
 */
function OperationToolbar({
  historyState,
  busy,
  selectedCount,
  onPurgeSelected,
}: Pick<OperationListProps, 'historyState' | 'busy' | 'onPurgeSelected'> & {
  selectedCount: number;
}) {
  const { history, statuses } = historyState;
  const statusOptions = Object.keys(statuses).map(function statusOption(status) {
    return {
      value: status,
      label: appstrings.status[status as keyof typeof appstrings.status] ?? status,
    };
  });
  return (
    <div className="list-toolbar">
      <div className="toolbar-group">
        <Select
          aria-label={appstrings.statusFilter}
          size="xs"
          value={historyState.statusFilter}
          data={[{ value: '', label: appstrings.allStatuses }, ...statusOptions]}
          onChange={function selectStatus(status) {
            historyState.filterStatus(status ?? '');
          }}
          allowDeselect={false}
        />
        <Select
          aria-label={appstrings.typeFilter}
          size="xs"
          value={historyState.typeFilter}
          data={[
            { value: '', label: appstrings.allTypes },
            ...Object.entries(appstrings.type).map(function typeOption([value, label]) {
              return { value, label };
            }),
          ]}
          onChange={function selectType(actionType) {
            historyState.filterType(actionType ?? '');
          }}
          allowDeselect={false}
        />
        {selectedCount > 0 && (
          <Button color="red" variant="light" size="xs" disabled={busy} onClick={onPurgeSelected}>
            {formatText(appstrings.purgeSelected, { count: selectedCount })}
          </Button>
        )}
      </div>
      <div className="toolbar-group">
        <Text className="sort-caption" size="xs">
          <ArrowUpDown size={13} aria-hidden="true" />
          {appstrings.pendingFirst}
        </Text>
        {Boolean(history?.pending) && (
          <Text size="xs" className="pending-count">
            {formatText(appstrings.pendingCount, { count: history?.pending ?? 0 })}
          </Text>
        )}
        <Text size="xs" className="operation-count">
          {formatText(appstrings.operationCount, { count: history?.total ?? 0 })}
        </Text>
        <IconControl
          controlName={appstrings.refresh}
          variant="subtle"
          color="gray"
          size={28}
          onClick={function refresh() {
            void historyState.refresh();
          }}
        >
          <RefreshCw size={16} aria-hidden="true" />
        </IconControl>
      </div>
    </div>
  );
}

/** Shows the empty-history message for the current filters. */
function EmptyHistory({ filtered }: { filtered: boolean }) {
  return (
    <div className="empty-state">
      <div className="empty-icon">
        <FolderOpen size={28} strokeWidth={1.5} aria-hidden="true" />
      </div>
      <Text fw={600}>{filtered ? appstrings.filteredEmptyTitle : appstrings.emptyTitle}</Text>
      <Text size="sm" maw={420} ta="center" className="empty-description">
        {filtered ? appstrings.filteredEmptyDescription : appstrings.emptyDescription}
      </Text>
    </div>
  );
}
