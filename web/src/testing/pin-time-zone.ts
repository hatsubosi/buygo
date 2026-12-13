// Runs before every spec file (angular.json test.options.setupFiles): the
// device is in Asia/Taipei and the deployment's default zone is Asia/Taipei,
// whatever machine runs the tests (and its TZ). A test that needs another
// device calls overrideDeviceTimeZone() itself; this puts it back after each test.
import { afterEach, beforeEach } from 'vitest';
import {
  overrideDeviceTimeZone,
  setDefaultTimeZone,
  FALLBACK_TIME_ZONE,
} from '../app/shared/utils/local-time';

function pin(): void {
  overrideDeviceTimeZone('Asia/Taipei');
  setDefaultTimeZone(FALLBACK_TIME_ZONE);
}

beforeEach(pin);
afterEach(pin);
