import { inject, Injectable } from '@angular/core';
import { createClient } from '@connectrpc/connect';
import { type ImagePurpose, UploadService } from '../api/gen/buygo/v1/upload_pb';
import { TransportToken } from '../providers/transport.token';
import { shrinkImage } from './shrink-image';

export interface UploadedImage {
  /** Goes into the settings or product (cover_image_key, image_key). */
  key: string;
  /** For the preview until the next save. */
  publicUrl: string;
}

/**
 * Uploads one image: shrink it in the browser, then send it to the API, which
 * turns it into the WebP the site shows. The key means nothing until a save
 * attaches it.
 */
@Injectable({ providedIn: 'root' })
export class ImageUploadService {
  private readonly client = createClient(UploadService, inject(TransportToken));

  /** Throws ImageError (a sentence to show) or the ConnectError of UploadImage. */
  async upload(file: Blob, purpose: ImagePurpose): Promise<UploadedImage> {
    const blob = await shrinkImage(file);
    const res = await this.client.uploadImage({
      purpose,
      image: new Uint8Array(await blob.arrayBuffer()),
    });
    return { key: res.imageKey, publicUrl: res.publicUrl };
  }
}
