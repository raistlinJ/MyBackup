// Copyright © 2026 Jaime C. Acosta

import { readFileSync } from 'node:fs';
import { createInterface } from 'node:readline';
import { Tokenizer } from '@huggingface/tokenizers';
import jpeg from 'jpeg-js';
import * as ort from 'onnxruntime-web';

ort.env.wasm.numThreads = 2;
const size = 224;
const means = [0.48145466, 0.4578275, 0.40821073];
const deviations = [0.26862954, 0.26130258, 0.27577711];
const tokenizer = new Tokenizer(JSON.parse(readFileSync('tokenizer.json')), JSON.parse(readFileSync('tokenizer_config.json')));
const options = {executionProviders: ['wasm']};
const textModel = await ort.InferenceSession.create('text_model_quantized.onnx', options);
const visionModel = await ort.InferenceSession.create('vision_model_quantized.onnx', options);

function imageTensor(encoded) {
  const { data, width, height } = jpeg.decode(Buffer.from(encoded, 'base64'), {maxResolutionInMP: 1});
  const edge = Math.min(width, height);
  const xOrigin = (width - edge) / 2;
  const yOrigin = (height - edge) / 2;
  const area = size * size;
  const pixels = new Float32Array(3 * area);
  for (let y = 0; y < size; y++) {
    const sourceY = Math.floor(yOrigin + (y + 0.5) * edge / size);
    for (let x = 0; x < size; x++) {
      const sourceX = Math.floor(xOrigin + (x + 0.5) * edge / size);
      const source = 4 * (sourceY * width + sourceX);
      const target = y * size + x;
      for (let channel = 0; channel < 3; channel++) {
        pixels[channel * area + target] = (data[source + channel] / 255 - means[channel]) / deviations[channel];
      }
    }
  }
  return new ort.Tensor('float32', pixels, [1, 3, size, size]);
}

async function embedText(text) {
  const {ids} = tokenizer.encode(text);
  // CLIP has 77 positions, including its start and end tokens.
  const tokens = ids.length > 77 ? [...ids.slice(0, 76), ids.at(-1)] : ids;
  const input = new ort.Tensor('int64', BigInt64Array.from(tokens, BigInt), [1, tokens.length]);
  const {text_embeds} = await textModel.run({input_ids: input}, ['text_embeds']);
  return text_embeds.data;
}

async function embedImage(encoded) {
  const {image_embeds} = await visionModel.run({pixel_values: imageTensor(encoded)}, ['image_embeds']);
  return image_embeds.data;
}

process.stdout.write('{"ready":true}\n');
for await (const line of createInterface({input: process.stdin, crlfDelay: Infinity})) {
  try {
    const {text, image} = JSON.parse(line);
    const vector = text !== undefined ? await embedText(text) : await embedImage(image);
    const magnitude = Math.hypot(...vector);
    if (!Number.isFinite(magnitude) || magnitude === 0) throw new Error('Invalid embedding');
    process.stdout.write(JSON.stringify({vector: Array.from(vector, value => value / magnitude)}) + '\n');
  } catch (error) {
    process.stderr.write(`${error.message}\n`);
    process.stdout.write('{"failed":true}\n');
  }
}
