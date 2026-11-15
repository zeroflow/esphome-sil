"""fan_meter: the measuring firmware's instrument (plan 07-04, MEAS-02, MEAS-03).

One FanMeter drives four fan ports through stock float outputs and counts four tach inputs with
four PCNT units on the ESP32-C6. The sequencer, batcher and fail-safe are the portable core in
meter_core.h; this package only declares the YAML surface and binds a backend: the ESP32 one
(backend_pcnt.cpp) or, on the host platform, the sim_bus one (backend_sim.cpp, plan 07-10), where the
duty goes out through sim_bus outputs and the counts come from sim_bus `mode: count` sensors.

The complete `fan_meter:` block lives in each platform file (meter-c6.yaml here) and never in
meter-common.yaml: ESPHome's package merge concatenates lists without ids, so a `ports:` list split
across two files would become eight ports. cv.Length(min=4, max=4) turns any other merged count
into a configuration error.
"""

from esphome import pins
import esphome.codegen as cg
from esphome.components import output, text_sensor
from esphome.components.esp32 import include_builtin_idf_component
import esphome.config_validation as cv
from esphome.const import CONF_ID, CONF_OUTPUT
from esphome.core import CORE

CODEOWNERS = ["@zeroflow"]

fan_meter_ns = cg.esphome_ns.namespace("fan_meter")
FanMeter = fan_meter_ns.class_("FanMeter", cg.Component)

CONF_PORTS = "ports"
CONF_TACH_PIN = "tach_pin"
CONF_LEDC_CHANNEL = "ledc_channel"
CONF_COUNT = "count"
CONF_MAX_DUTY = "max_duty"
CONF_SAMPLE_MS = "sample_ms"
CONF_BATCH = "batch"
CONF_FILTER_US = "filter_us"
CONF_SAMPLES = "samples"
CONF_EVENTS = "events"
CONF_INFO = "info"

PORT_COUNT = 4

def count_sensor_id(value):
    """The `count` key of a port: the id of a sim_bus sensor with `mode: count`, host platform only.

    The class is imported here, not at module level, because the ESP32 build has no sim_bus component.
    """
    if CORE.is_esp32:
        raise cv.Invalid(f"{CONF_COUNT} is only valid on the host platform")
    try:
        from esphome.components.sim_bus.sensor import SimCountSensor
    except ImportError as err:
        raise cv.Invalid(
            f"{CONF_COUNT} needs the sim_bus external component (external_components: ../../components)"
        ) from err
    return cv.use_id(SimCountSensor)(value)


PORT_SCHEMA = cv.Schema(
    {
        cv.Required(CONF_OUTPUT): cv.use_id(output.FloatOutput),
        # The two keys below belong to the ESP32 backend: required there, refused elsewhere
        # (checked in validate_ports, once the target platform is known).
        cv.Optional(CONF_TACH_PIN): pins.internal_gpio_input_pin_schema,
        cv.Optional(CONF_LEDC_CHANNEL): cv.int_range(min=0, max=5),
        # The host backend's counter: required on the host platform, refused on esp32.
        cv.Optional(CONF_COUNT): count_sensor_id,
    }
)


def validate_timing(config):
    """The same limits meter_core.h enforces, so a bad value is a config error, not a silent default."""
    sample_ms = config[CONF_SAMPLE_MS]
    batch = config[CONF_BATCH]
    if sample_ms % 10 != 0:
        raise cv.Invalid(f"{CONF_SAMPLE_MS} must be a multiple of 10, got {sample_ms}")
    if sample_ms * batch > 2000:
        raise cv.Invalid(
            f"{CONF_SAMPLE_MS} x {CONF_BATCH} = {sample_ms * batch} ms; a publish may span at most 2000 ms"
        )
    return config


def validate_ports(config):
    ports = config[CONF_PORTS]
    for i, port in enumerate(ports):
        with cv.prepend_path([CONF_PORTS, i]):
            if CORE.is_esp32:
                for key in (CONF_TACH_PIN, CONF_LEDC_CHANNEL):
                    if key not in port:
                        raise cv.Invalid(f"{key} is required on esp32", path=[key])
            else:
                for key in (CONF_TACH_PIN, CONF_LEDC_CHANNEL):
                    if key in port:
                        raise cv.Invalid(f"{key} is only valid on esp32", path=[key])
                if CONF_COUNT not in port:
                    raise cv.Invalid(f"{CONF_COUNT} is required on the host platform", path=[CONF_COUNT])
    return config


CONFIG_SCHEMA = cv.All(
    cv.Schema(
        {
            cv.GenerateID(): cv.declare_id(FanMeter),
            # 11 bits at 25 kHz on the ESP32-C6 (ESPHome's ledc picks the deepest resolution that
            # fits: 80 MHz / 2^11 >= 25 kHz). Spike S5 reads the register back.
            cv.Optional(CONF_MAX_DUTY, default=2047): cv.int_range(min=1, max=65535),
            cv.Optional(CONF_SAMPLE_MS, default=100): cv.int_range(min=10, max=1000),
            cv.Optional(CONF_BATCH, default=5): cv.int_range(min=1, max=10),
            # Glitch filter of the PCNT units; 13 us is the stock pulse_counter default and the
            # hardware maximum, so the instrument sees what the product sees.
            cv.Optional(CONF_FILTER_US, default=13): cv.int_range(min=0, max=13),
            cv.Required(CONF_SAMPLES): cv.use_id(text_sensor.TextSensor),
            cv.Required(CONF_EVENTS): cv.use_id(text_sensor.TextSensor),
            cv.Required(CONF_INFO): cv.use_id(text_sensor.TextSensor),
            cv.Required(CONF_PORTS): cv.All(
                cv.ensure_list(PORT_SCHEMA), cv.Length(min=PORT_COUNT, max=PORT_COUNT)
            ),
        }
    ).extend(cv.COMPONENT_SCHEMA),
    validate_timing,
    validate_ports,
)


async def to_code(config):
    var = cg.new_Pvariable(config[CONF_ID])
    await cg.register_component(var, config)

    cg.add(var.set_max_duty(config[CONF_MAX_DUTY]))
    cg.add(var.set_sample_ms(config[CONF_SAMPLE_MS]))
    cg.add(var.set_batch(config[CONF_BATCH]))
    cg.add(var.set_filter_us(config[CONF_FILTER_US]))

    cg.add(var.set_samples(await cg.get_variable(config[CONF_SAMPLES])))
    cg.add(var.set_events(await cg.get_variable(config[CONF_EVENTS])))
    cg.add(var.set_info(await cg.get_variable(config[CONF_INFO])))

    for i, port in enumerate(config[CONF_PORTS]):
        cg.add(var.set_output(i, await cg.get_variable(port[CONF_OUTPUT])))
        if CORE.is_esp32:
            cg.add(var.set_tach_pin(i, await cg.gpio_pin_expression(port[CONF_TACH_PIN])))
            cg.add(var.set_ledc_channel(i, port[CONF_LEDC_CHANNEL]))
        else:
            cg.add(var.set_count(i, await cg.get_variable(port[CONF_COUNT])))

    if CORE.is_esp32:
        include_builtin_idf_component("esp_driver_pcnt")
        include_builtin_idf_component("esp_driver_ledc")
        cg.add_define("USE_FAN_METER_PCNT")
    else:
        cg.add_define("USE_FAN_METER_SIM")
