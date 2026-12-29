#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Makes the models small and ready to load: models.py SPEEDASR_ONNX SILERO.onnx OUT

Multiplications get 8-bit weights, which makes the recognizer 72 instead of 263 MB. The result is in
the form that ONNX Runtime can use straight from the file."""
import os
import sys

import onnxruntime as ort
from onnxruntime.quantization import QuantType, quantize_dynamic

source, silero, out = sys.argv[1:4]
os.makedirs(out, exist_ok=True)


def ready(model, name):
    o = ort.SessionOptions()
    o.graph_optimization_level = ort.GraphOptimizationLevel.ORT_ENABLE_EXTENDED  # more would only suit this computer
    o.optimized_model_filepath = f"{out}/{name}.ort"
    o.add_session_config_entry("session.save_model_format", "ORT")
    ort.InferenceSession(model, o, providers=["CPUExecutionProvider"])
    print(f"{name}.ort {os.path.getsize(f'{out}/{name}.ort')}")


for part in ("encoder", "decoder", "joiner"):
    model = f"{source}/{part}-epoch-99-avg-1.onnx"
    if part != "decoder":  # the decoder is a table, there is nothing to multiply
        small = f"{out}/{part}.small.onnx"
        quantize_dynamic(model, small, op_types_to_quantize=["MatMul"], weight_type=QuantType.QInt8)
        ready(small, part)
        os.remove(small)
    else:
        ready(model, part)
ready(silero, "speech")
