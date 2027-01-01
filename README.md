# CAN Monitor

**See what your car is doing, on your Windows laptop.**

CAN Monitor is a free program that talks to your car through the OBD2 port, the plug that garages also use. Connect a small adapter and you can see live values, find out why a warning light is on, and record a drive to look at later.

![Live values of a simulated Opel Vivaro in CAN Monitor](images/live-values.png)

*Live values, shown here with the built-in simulated car.*

**[Download for Windows](https://github.com/Mr-joep/OBD/releases/latest)** · [Website](https://obd.mr-joep.nl) · [What is new](CHANGELOG.md)

## What you can do with it

- **Live values:** engine speed, temperatures, boost pressure, battery voltage and many more, with graphs.
- **Fault codes:** see which control units report a problem. After a repair you can clear them: the engine, and on Volkswagen, Audi, Skoda, SEAT and Cupra also the brakes and other control units.
- **Service:** on Volkswagen, Audi, Skoda, SEAT and Cupra, see when the inspection and oil change are due, and reset the reminder when the work is done. Tried on a Caddy 4; other cars may refuse the reset.
- **Driving screen:** a few values in large numbers, with an alarm when one gets too high or too low.
- **Recordings:** save a drive, play it back, or open it in Excel.
- **Garage:** keep the fault history, mileage and notes of each car.
- **Raw CAN traffic:** for people who want to study the messages between the control units. This needs a CAN adapter.

## Does it work with my car?

Most cars with an OBD2 port give the standard values and the fault codes of the engine. Some makes give much more:

| Make | Extra | Tried on a real car |
|---|---|---|
| Volkswagen, Audi, Skoda, SEAT, Cupra | Boost, oil, torque, ignition and more | Golf 7 1.5 TSI, Skoda Fabia 3 1.0 TSI, Caddy 4 1.0 TSI |
| Peugeot, Citroën, DS, newer Opel | Turbo, particulate filter, AdBlue and more | Opel Vivaro 2023 diesel, engine idling |
| Honda hybrids | Hybrid battery | Civic Hybrid 2008 |
| Ford | Tyre pressure, battery, temperatures and more | Not yet, from public lists |
| Mazda | Tyre pressure, oil and more | Not yet, from public lists |
| Hyundai, Kia | Tyre pressure, oil, gearbox, battery of hybrids and more | Not yet, from public lists |
| Toyota, Lexus | Wheel speeds, fuel, battery and more | Not yet, from public lists |
| Renault, Dacia | Oil, boost, torque and more | Not yet, from public lists |
| Nissan | Tyre pressure, oil temperature | Not yet, from public lists |

Look up your own car on [Supported cars](https://obd.mr-joep.nl/supported).

Many electric cars do not give the standard values.

The project is young. These parts have only been tested with simulated cars so far:

- CAN adapters
- Clearing the fault codes of the engine
- Fault codes of ABS, airbag and other control units, except on Volkswagen and Skoda

## What you need

- A laptop with Windows 10 or 11
- An adapter for the OBD2 port:

| Adapter | Good for |
|---|---|
| ELM327 with classic Bluetooth or USB | Live values and fault codes. The easiest way to start |
| CAN adapter with `candleLight` firmware, such as the DSD TECH SH-C31G | The same, plus raw CAN traffic. You have to connect the wires yourself |
| CAN adapter with `slcan` firmware | The same, but it may not be completely silent when it should only listen |

**Before you buy:** ELM327 adapters with Wi-Fi or Bluetooth LE ("BLE", often sold "for iPhone") do not work.

## Getting started

1. Download `CANMonitor-Setup.exe` from [Releases](https://github.com/Mr-joep/OBD/releases/latest) and run it. Windows may warn about an unknown publisher, because the installer has no paid certificate. Press **More info → Run anyway**.
2. Plug the adapter into the car and switch on the ignition.
3. For a Bluetooth adapter: pair it in the Windows settings. The PIN is often `1234` or `0000`. Close phone apps that use the adapter.
4. Open CAN Monitor, choose **Live reading**, pick your adapter and press **Connect**.
5. Press **Choose values…** to pick what you want to see. Fewer values update faster.

**No adapter yet?** Turn on **Settings → Developer mode** and connect to a simulated car.

<details>
<summary>Connecting a CAN adapter with loose wires</summary>

Use an OBD2 plug with open wires:

| OBD2 pin | Adapter |
|---|---|
| 6 | CANH |
| 14 | CANL |
| 5 | GND |

- Switch the 120 Ω resistor on the adapter **off**.
- Find the wires with a multimeter; colours differ per cable.
- Insulate every unused wire separately. **Pin 16 always carries 12 V.**
- Keep the bit rate at 500 kbit/s unless you know that your car uses another one. A wrong bit rate can disturb the car's network.
- **Listen only** sends nothing to the car. Turn it off to read live values and fault codes.

</details>

## Is it safe for my car?

The program is made to read. The only things it can change are clearing fault codes and resetting the service reminder. It asks you first, makes a backup, and only does it when the car stands still. For the codes of the engine, the engine must be off. It never clears the airbag. It cannot change other settings or the software of a control unit.

Do not operate it while you are driving. Let a passenger do that, or park first.

## Do I need an account?

No. Live values, reading fault codes and recordings work without an account and without internet.

A free account on [obd.mr-joep.nl](https://obd.mr-joep.nl) adds:

- Your cars and their history on every laptop
- The meaning of fault codes, for up to 100 different codes a day. Your laptop remembers them. This is for versions after 0.1.0; version 0.1.0 has a short list built in
- Sending a scan of your car, to help us support it

There are no advertisements or trackers. The [privacy page](https://obd.mr-joep.nl/privacy) says what is kept and for how long.

Recordings stay on your PC, in `Documents\CAN Monitor`. They can contain the identification number (VIN) of your car, so check them before you share them.

## Helping

- **Your car:** connect, press **Scan car** and send the file. It is the best way to get your car supported better.
- **Something wrong?** [Open an issue](https://github.com/Mr-joep/OBD/issues) with your car, your adapter and what you saw. Leave out the VIN.
- **Code:** read [CONTRIBUTING.md](CONTRIBUTING.md) first.

## Building it yourself

You need [Go](https://go.dev/dl/) 1.27 or newer.

```powershell
go test ./...
go build -tags desktop,production -ldflags "-s -w -H windowsgui" -o CANMonitor.exe .
```

The window is in `frontend/`, talking to cars in `internal/obd/`, and the simulated cars in `internal/sim/`.

## Licence

You may use, change and share CAN Monitor, but **not commercially**. A garage may not use it for paid work. The code has the [PolyForm Noncommercial License 1.0.0](LICENSE.md).

The car data has its own licence, [CC BY-SA 4.0](cars/LICENSE). Parts of it come from [OBDb](https://github.com/OBDb).
