import { inject, Injectable } from '@angular/core';
import { createClient } from '@connectrpc/connect';
import { type ImagePurpose, UploadService } from '../api/gen/buygo/v1/upload_pb';
import { TransportToken } from '../providers/transport.token';
import { ImageError, shrinkImage } from './shrink-image';

export interface UploadedImage {
  /** Goes into the settings or product (cover_image_key, image_key). */
  key: string;
  /** For the preview until the next save. */
  publicUrl: string;
}

/**
 * Uploads one image the way 2-9 set up: shrink it in the browser, ask for a
 * signed URL, then PUT the bytes straight to storage with the same
 * Content-Type and `If-None-Match: *`. The key means nothing until a save
 * attaches it.
 */
@Injectable({ providedIn: 'root' })
export class ImageUploadService {
  private readonly client = createClient(UploadService, inject(TransportToken));

  /** Throws ImageError (a sentence to show) or the ConnectError of CreateImageUpload. */
  async upload(file: Blob, purpose: ImagePurpose): Promise<UploadedImage> {
    const blob = await shrinkImage(file);
    const res = await this.client.createImageUpload({
      purpose,
      contentType: blob.type,
      sizeBytes: BigInt(blob.size),
    });
    let put: Response;
    try {
      put = await fetch(res.uploadUrl, {
        method: 'PUT',
        headers: { 'Content-Type': blob.type, 'If-None-Match': '*' },
        body: blob,
      });
    } catch {
      throw new ImageError('連不上圖片儲存服務，請再試一次');
    }
    if (!put.ok) throw new ImageError('圖片上傳失敗，請再試一次');
    return { key: res.imageKey, publicUrl: res.publicUrl };
  }
}
