import {
  List,
  Locate,
  Run,
  Statuses,
  UpdateSettings,
  DirectoryExists,
  RuleMalformed,
  OpenConfiguration,
} from '../../bindings/github.com/shdeen/saferm/cmd/saferm-app/operationservice';
import {
  ChooseDirectory,
  ChooseFile,
} from '../../bindings/github.com/shdeen/saferm/cmd/saferm-app/filedialogs';
import type { Request } from '../../bindings/github.com/shdeen/saferm/internal/saferm/models';
import type { Settings } from '../../bindings/github.com/shdeen/saferm/internal/config/models';

/**
 * Resolves when the last queued configuration read, save, or reset settles, even if that
 * request fails.
 */
let configurationRequest: Promise<unknown> = Promise.resolve();

/**
 * An operation request names a command, its result carries the returned data, and a
 * confirmation contains a question for the user.
 */
export type {
  Request,
  Result,
  Confirmation,
} from '../../bindings/github.com/shdeen/saferm/internal/saferm/models';
/** Describes the history record for a delete or move. */
export type { Action } from '../../bindings/github.com/shdeen/saferm/internal/store/models';
/**
 * The desktop service returns a history location for a lookup, a page for a list request, and
 * an operation response for a command.
 */
export type {
  ActionLocation,
  ActionPage,
  OperationResponse,
} from '../../bindings/github.com/shdeen/saferm/cmd/saferm-app/models';
/** Identifies the outcome of a desktop operation request. */
export { Outcome } from '../../bindings/github.com/shdeen/saferm/cmd/saferm-app/models';
/** Describes the configuration shared by the desktop and command line. */
export type { Settings } from '../../bindings/github.com/shdeen/saferm/internal/config/models';

/** Returns the requested page of actions matching the type and status filters. */
export const getOperationPage = List;
/** Returns each status code keyed by its status name. */
export const getOperationStatuses = Statuses;
/**
 * Returns the page containing the requested action ID at the given page size, with any filters
 * that exclude it cleared. The location reports whether the action exists.
 */
export const locateOperation = Locate;
/** Prompts for an existing file. Returns the selected path, or an empty string on cancellation. */
export const chooseFile = ChooseFile;
/**
 * Prompts for an existing directory, starting in the supplied directory when it exists.
 * Returns the selected path, or an empty string on cancellation.
 */
export const chooseDirectory = ChooseDirectory;
/** Reports whether the path names an existing directory. */
export const directoryExists: (directoryPath: string) => Promise<boolean> = DirectoryExists;
/** Reports whether the review pattern is malformed. */
export const ruleMalformed: (pattern: string) => Promise<boolean> = RuleMalformed;
/** Opens the configuration file in its associated application. */
export const openConfiguration = OpenConfiguration;

/**
 * Queues the supplied setting changes after earlier configuration requests and returns a
 * promise for the saved settings.
 */
export function updateSettings(changes: Partial<Settings>) {
  const saveRequest = configurationRequest.then(function saveConfiguration() {
    return UpdateSettings({
      trashPath: null,
      retainPeriod: null,
      listLimit: null,
      cliNoNotify: null,
      requireReview: null,
      path: '',
      external: false,
      ...changes,
    });
  });
  configurationRequest = saveRequest.catch(function allowNextRequest() {});
  return saveRequest;
}

/**
 * Submits the request with empty defaults for omitted fields and returns a promise for the
 * operation response. Configuration commands wait for earlier configuration requests to
 * settle.
 */
export function runOperation(request: Partial<Request>) {
  /**
   * Supplies defaults for missing request fields and returns the desktop service’s response
   * promise.
   */
  function executeRequest() {
    return Run({
      ExtraArguments: [],
      Command: '',
      Source: '',
      Destination: '',
      Reason: '',
      Requester: '',
      Description: '',
      ID: '',
      IDs: [],
      Decision: '',
      Type: '',
      Status: '',
      Force: false,
      Orphans: false,
      Default: false,
      Setup: false,
      Reset: false,
      Confirmed: false,
      ConfirmedOccupant: null,
      CLI: false,
      Foreground: false,
      ...request,
    });
  }
  if (request.Command !== 'config') return executeRequest();
  const configRequest = configurationRequest.then(executeRequest);
  configurationRequest = configRequest.catch(function allowNextRequest() {});
  return configRequest;
}
