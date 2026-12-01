import { useCallback, useEffect, useRef, useState } from 'react';
import { getOperationPage, getOperationStatuses, type ActionPage } from '../bridge/operations';

/** Milliseconds between automatic history refreshes. */
const refreshInterval = 5000;

/**
 * Returns the filtered history page, status codes, loading and error state, and controls for
 * paging and refreshing. It refreshes on mount and whenever the revision, filters, or page
 * changes. Timed and window-focus refreshes run while the document is visible, and cleanup
 * removes both triggers and invalidates outstanding reads.
 */
export function useOperationHistory(revision: number) {
  const [history, setHistory] = useState<ActionPage>();
  const [statuses, setStatuses] = useState<Record<string, number | undefined>>({});
  const [statusFilter, setStatusFilter] = useState('');
  const [typeFilter, setTypeFilter] = useState('');
  const [pageNumber, setPageNumber] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(true);
  const [shownPages, setShownPages] = useState(0);
  const requestSequence = useRef(0);

  /**
   * Fetches the current page and status codes. Only the most recent request updates the
   * displayed page or error.
   */
  const refresh = useCallback(
    async function refreshHistory() {
      const currentSequence = ++requestSequence.current;
      try {
        const [operationPage, statusCodes] = await Promise.all([
          getOperationPage(typeFilter, statusFilter, pageNumber, pageSize),
          getOperationStatuses(),
        ]);
        if (currentSequence !== requestSequence.current) return;
        setHistory(operationPage);
        setStatuses(statusCodes ?? {});
        setError('');
      } catch (error) {
        if (currentSequence === requestSequence.current) setError(String(error));
      } finally {
        if (currentSequence === requestSequence.current) setLoading(false);
      }
    },
    [typeFilter, statusFilter, pageNumber, pageSize],
  );

  useEffect(
    /**
     * Refreshes the page and registers the interval and window focus listener. Returns their
     * cleanup function.
     */
    function refreshOnChange() {
      void refresh();
      /** Requests a history refresh while the document is visible. */
      function refreshWhenVisible() {
        if (!document.hidden) void refresh();
      }
      const intervalID = window.setInterval(refreshWhenVisible, refreshInterval);
      window.addEventListener('focus', refreshWhenVisible);
      /**
       * Invalidates outstanding reads, clears the refresh interval, and removes the focus
       * listener.
       */
      return function stopRefreshing() {
        requestSequence.current++;
        window.clearInterval(intervalID);
        window.removeEventListener('focus', refreshWhenVisible);
      };
    },
    [refresh, revision, shownPages],
  );

  /** Sets the status filter and returns to the first page. */
  function filterStatus(status: string) {
    setStatusFilter(status);
    setPageNumber(1);
  }
  /** Sets the operation type filter and returns to the first page. */
  function filterType(actionType: string) {
    setTypeFilter(actionType);
    setPageNumber(1);
  }
  /** Changes the number of actions per page and returns to the first page. */
  function resizePage(size: number) {
    setPageSize(size);
    setPageNumber(1);
  }
  /** Applies both filters and requests the given page, even when it is already displayed. */
  function showPage(actionType: string, status: string, page: number) {
    setTypeFilter(actionType);
    setStatusFilter(status);
    setPageNumber(page);
    setShownPages(function countShownPage(previousCount) {
      return previousCount + 1;
    });
  }

  return {
    history,
    statuses,
    statusFilter,
    typeFilter,
    filterStatus,
    filterType,
    pageSize,
    resizePage,
    setPageNumber,
    showPage,
    error,
    loading,
    refresh,
  };
}
