#pragma once

#define TANOKAMI_TRANSPORT TANOKAMI_LORA
#define DEVICE_ID "soil-node-01"
#define SITE_ID "field-01"
#define SENSOR_ID "soil-rs485-01"
#define LORA_NODE_ADDRESS 2
#define LORA_GATEWAY_ADDRESS 1
#define LORA_CHANNEL 0
// Copy to config_local.h. Use the same random radio key as this child's gateway entry.
#define LORA_KEY_HEX "REPLACE_WITH_64_RANDOM_HEX_DIGITS"
