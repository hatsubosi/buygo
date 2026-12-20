import { DOCUMENT } from '@angular/common';
import { Injectable, inject } from '@angular/core';

/**
 * The device's camera as a video stream, for scanning a code held up to it.
 * It asks for the back camera (a phone's, pointed at someone else's screen)
 * and takes whichever there is on a device with one camera, at about
 * 1280×720 where it can: enough to read a code at arm's length. The browser asks
 * the person the first time; the page has to be on https (or localhost).
 */
@Injectable({ providedIn: 'root' })
export class Camera {
  private readonly view = inject(DOCUMENT).defaultView;

  /** Rejects when there is no camera, or the person or the browser does not allow it. */
  async open(): Promise<MediaStream> {
    const devices = this.view?.navigator?.mediaDevices;
    if (typeof devices?.getUserMedia !== 'function') throw new Error('no camera');
    return devices.getUserMedia({
      audio: false,
      video: {
        facingMode: { ideal: 'environment' },
        width: { ideal: 1280 },
        height: { ideal: 720 },
      },
    });
  }

  /** Turns the camera off: its light goes out. */
  close(stream: MediaStream): void {
    for (const track of stream.getTracks()) track.stop();
  }
}
