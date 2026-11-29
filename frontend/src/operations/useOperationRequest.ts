import { useRef, useState } from 'react';
import { Outcome, runOperation, type OperationResponse, type Request } from '../bridge/operations';

/**
 * Runs operation requests one at a time.
 *
 * `run` resolves to the response of the request. A request that could not reach the
 * service resolves to a failed response that holds the error. A request made while
 * another is running is not sent, and resolves to undefined. `busy` tells whether a
 * request is running, and `revision` counts the requests that finished with any outcome
 * except a question.
 */
export function useOperationRequest() {
  const [busy, setBusy] = useState(false);
  const operationRunning = useRef(false);
  const [revision, setRevision] = useState(0);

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
