import { useRef, useState } from 'react';
import { Outcome, runOperation, type OperationResponse, type Request } from '../bridge/operations';

/**
 * Returns the operation submission function, its busy state, and the revision used to refresh
 * history. The revision advances when the service returns a response other than a
 * confirmation.
 */
export function useOperationRequest() {
  const [busy, setBusy] = useState(false);
  const operationRunning = useRef(false);
  const [revision, setRevision] = useState(0);

  /**
   * Submits the request unless another request is running, in which case it resolves to
   * undefined. It marks the request busy until it settles and returns either the service
   * response or a failed response containing the rejection.
   */
  async function run(request: Partial<Request>): Promise<OperationResponse | undefined> {
    if (operationRunning.current) return undefined;
    operationRunning.current = true;
    setBusy(true);
    try {
      const response = await runOperation(request);
      if (response.outcome !== Outcome.Confirmation)
        setRevision(function advanceRevision(previousRevision) {
          return previousRevision + 1;
        });
      return response;
    } catch (error) {
      return { result: {}, error: String(error), outcome: Outcome.Failed };
    } finally {
      operationRunning.current = false;
      setBusy(false);
    }
  }

  return { run, busy, revision };
}
