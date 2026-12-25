# Откуда берутся показания

| Показатель | Источник |
|---|---|
| Загрузка ЦП | счётчик `Processor Information \ % Processor Utility`; если его нет, `% Processor Time` |
| Скорость ЦП | базовая частота из реестра × `% Processor Performance` |
| Ядра, сокеты, кэш | `GetLogicalProcessorInformationEx` |
| Процессы, потоки, дескрипторы, выделенная память, пулы | `GetPerformanceInfo` |
| Память | `GlobalMemoryStatusEx`, кэш из счётчиков `Memory \ Standby…` и `Modified…` |
| Модули памяти | таблица SMBIOS, тип 17 |
| Диски | счётчики `PhysicalDisk`; активное время = 100 % − `% Idle Time` |
| Сеть | `GetIfTable2`, разница счётчиков за секунду |
| ГП | счётчики `GPU Engine` и `GPU Adapter Memory`; загрузка карты равна загрузке самого занятого блока |
| Температура ГП | `D3DKMTQueryAdapterInfo`, `ADAPTERPERFDATA` |

Счётчики открываются через `PdhAddEnglishCounter`, поэтому язык Windows не важен. Права администратора не нужны.
