import { DOCUMENT } from '@angular/common';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it, vi } from 'vitest';
import { Camera } from './camera';

function setup(mediaDevices?: unknown) {
  TestBed.configureTestingModule({
    providers: [{ provide: DOCUMENT, useValue: { defaultView: { navigator: { mediaDevices } } } }],
  });
  return TestBed.inject(Camera);
}

describe('Camera', () => {
  it('asks for the back camera, without sound', async () => {
    const stream = {} as MediaStream;
    const getUserMedia = vi.fn().mockResolvedValue(stream);
    const camera = setup({ getUserMedia });
    await expect(camera.open()).resolves.toBe(stream);
    expect(getUserMedia).toHaveBeenCalledWith({
      audio: false,
      video: {
        facingMode: { ideal: 'environment' },
        width: { ideal: 1280 },
        height: { ideal: 720 },
      },
    });
  });

  it('fails where the browser offers no camera, or the person says no', async () => {
    await expect(setup().open()).rejects.toThrow('no camera');
    TestBed.resetTestingModule();
    const denied = new Error('NotAllowedError');
    const camera = setup({ getUserMedia: vi.fn().mockRejectedValue(denied) });
    await expect(camera.open()).rejects.toBe(denied);
  });

  it('stops every track when it is closed', () => {
    const tracks = [{ stop: vi.fn() }, { stop: vi.fn() }];
    setup().close({ getTracks: () => tracks } as unknown as MediaStream);
    expect(tracks.every((t) => t.stop.mock.calls.length === 1)).toBe(true);
  });
});
