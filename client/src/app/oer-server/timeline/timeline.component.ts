/*
 * oerc, alias oer-collector
 * Copyright (C) 2021-2026 emschu[aet]mailbox.org
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as
 * published by the Free Software Foundation, either version 3 of the
 * License, or (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public
 * License along with this program.
 * If not, see <https://www.gnu.org/licenses/>.
 */
import {AfterViewInit, ChangeDetectionStrategy, Component, effect, HostListener, inject, OnDestroy, OnInit, signal} from '@angular/core';
import {toObservable} from '@angular/core/rxjs-interop';
import {ApiService} from '../api.service';
import {DataGroup, DataItem, IdType, Timeline, TimelineEventPropertiesResult, TimelineOptions, TimelineWindow} from 'vis-timeline';
import {Channel, ProgramEntry, ProgramEntryEssential, StatusResponse} from '../entities';
import {Subscription} from 'rxjs';
import {environment} from '../../../environments/environment';
import {first, skip} from 'rxjs/operators';
import {StateService} from '../state.service';
import flatpickr from 'flatpickr';
import * as flatPickrLang from 'flatpickr/dist/l10n/de';
import {DataSet} from 'vis-data';
import {AppDatePipe} from '../../util/app-date.pipe';
import {FormsModule} from '@angular/forms';
import dayjs from 'dayjs';

type DeepPartial<T> = T extends any[] | Function | Node ? T : T extends object ? {
  [key in keyof T]?: DeepPartial<T[key]>;
} : T;
type UpdateItem<Item, IdProp extends string> = DeepPartial<Item & Record<IdProp, string | number>> & Record<IdProp, string | number>;
import FlatPickrInstance = flatpickr.Instance;

interface TimelineGroup extends DataGroup {
  priority: number;
}

@Component({
  selector: 'app-oer-timeline',
  templateUrl: './timeline.component.html',
  styleUrls: ['./timeline.component.scss'],
  changeDetection: ChangeDetectionStrategy.Eager,
  standalone: true,
  imports: [
    AppDatePipe,
    FormsModule
  ]
})
export class TimelineComponent implements OnInit, OnDestroy, AfterViewInit {

  public apiService = inject(ApiService);
  private stateService = inject(StateService);

  constructor() {
    this.items = new DataSet();
    this.channels = [];

    effect(() => {
      const value = this.apiService.channelsSignal();
      if (value && this.timeLine) {
        this.channels = value.data;
        const groupData: TimelineGroup[] = value.data.map(
          (singleChannel: Channel) => ({
            id: singleChannel.id,
            content: singleChannel.title,
            subgroupStack: true,
            priority: singleChannel.priority
          })
        );
        this.timeLine.setGroups(groupData);
      }
    });

    effect(() => {
      const showDeprecated = this.showDeprecatedEntries();
      this.stateService.setShowDeprecatedEntries(showDeprecated);
      this.timeLine?.setItems(this.items);
      if (this.timeLine) {
        this.apiService.fetchProgramForDay(new Date(this.timeLine.getWindow().start));
      }
    });
  }

  private static i = 0;
  public channels: Channel[];
  public items: DataSet<DataItem, 'id'>;
  public timeLine?: Timeline;
  currentProgramEntry?: ProgramEntry;
  isEntryLoading = false;
  isModalOpen = false;
  isMissingDataModalOpen = false;

  // bound to form-switch-control + initial value
  showDeprecatedEntries = signal(this.stateService.getShowDeprecatedEntries());

  // subscriptions managed by this component
  programSubscription?: Subscription;
  loadingSubscription?: Subscription;
  showDeprecatedEntriesSubscription?: Subscription;
  // private latestSelectedDate: Date | null = null;
  private dateTimePickrInstance?: FlatPickrInstance;

  private readonly _datePickerFormat = 'DD.MM.YY HH:mm';

  private status$ = toObservable(this.apiService.statusSubject);
  private showDeprecated$ = toObservable(this.showDeprecatedEntries);
  private program$ = toObservable(this.apiService.programSubject);

  ngOnInit(): void {
    this.initTimeLine();

    this.status$.pipe(first()).subscribe((statusResponse: StatusResponse | null) => {
      this.dateTimePickrInstance = flatpickr('#timeline_date_range_picker', {
        locale: flatPickrLang.German,
        now: dayjs().locale(environment.locale).format(),
        enableTime: true,
        allowInput: false,
        time_24hr: true,
        clickOpens: true,
        dateFormat: this._datePickerFormat,
        altFormat: this._datePickerFormat,
        defaultHour: 18,
        enableSeconds: false,
        minuteIncrement: 15,
        mode: 'single',
        defaultDate: dayjs().locale(environment.locale).format(),
        onChange: (selectedDates: Date[], dateStr: string, _: FlatPickrInstance) => {
          if (selectedDates.length === 0) {
            return;
          }
          if (this.timeLine) {
            this.timeLine.moveTo(dayjs(selectedDates[0]).toISOString(), {animation: false});
          }
        },
        parseDate: (dateString, format) => {
          const timezonedDate = dayjs(dateString, format).locale(environment.locale);
          return new Date(
            timezonedDate.year(),
            timezonedDate.month(),
            timezonedDate.date(),
            timezonedDate.hour(),
            timezonedDate.minute()
          );
        },
        formatDate: (date, format) => {
          return dayjs(date).format(format);
        },
      }) as FlatPickrInstance;

      if (statusResponse?.data_start_time && statusResponse?.data_end_time) {
        this.dateTimePickrInstance.set({
          minDate: dayjs(statusResponse?.data_start_time).format(),
          maxDate: dayjs(statusResponse?.data_end_time).format(),
        });
      }
    });
    this.moveToNow();
  }

  ngOnDestroy(): void {
    this.programSubscription?.unsubscribe();
    this.loadingSubscription?.unsubscribe();
    this.showDeprecatedEntriesSubscription?.unsubscribe();

    this.timeLine?.destroy();
  }

  ngAfterViewInit(): void {
    this.moveToNow();
  }

  @HostListener('window:resize')
  onWindowResize(): void {
    if (this.timeLine) {
      const height = this.calculateTimelineHeight();
      this.timeLine.setOptions({maxHeight: height, minHeight: height});
    }
  }

  private calculateTimelineHeight(): number {
    const container = document.getElementById('program_timeline');
    if (!container) {
      return window.innerHeight;
    }

    const containerStyles = getComputedStyle(container);
    const verticalMargins = (parseFloat(containerStyles.marginTop) || 0) +
      (parseFloat(containerStyles.marginBottom) || 0);
    const menu = container.querySelector<HTMLElement>('.menu');
    const menuHeight = menu?.getBoundingClientRect().height ?? 0;
    const containerTop = container.getBoundingClientRect().top + window.scrollY;

    // Use the space that is left on the screen for the timeline itself.
    return Math.max(450, Math.floor(window.innerHeight - containerTop - menuHeight - verticalMargins));
  }

  initTimeLine(): void {
    // DOM element where the Timeline will be attached
    const container = document.getElementById('program_timeline');
    if (!container) {
      console.error('Missing element #timeline');
      return;
    }
    this.loadProgramItems();

    // create groups
    const groups: DataSet<TimelineGroup> = new DataSet({fieldId: 'id'});
    const now = dayjs().locale(environment.locale);
    const timelineHeight = this.calculateTimelineHeight();
    const options: TimelineOptions = {
      align: 'center',
      locale: environment.locale,
      stack: false,
      stackSubgroups: true,
      start: now.clone().subtract(1, 'hour').toISOString(),
      end: now.clone().add(3, 'hour').toISOString(),
      timeAxis: {scale: 'minute', step: 15},
      orientation: 'top',
      zoomable: true,
      showCurrentTime: true,
      clickToUse: false,
      horizontalScroll: false,
      verticalScroll: true,
      zoomMin: 1000 * 60 * 60 * 2,
      zoomKey: 'ctrlKey',
      zoomMax: 200000000,
      maxHeight: timelineHeight,
      minHeight: timelineHeight,
      moveable: false,
      multiselect: false,
      multiselectPerGroup: false,
      rtl: false,
      selectable: true,
      editable: false,
      groupOrder(a: TimelineGroup, b: TimelineGroup): number {
        if (a.id === b.id) {
          return 0;
        }
        return a.priority - b.priority;
      },
      margin: {
        item: 5,
        axis: 1
      },
      tooltip: {
        followMouse: true,
        overflowMethod: `cap`
      },
    };

    // Create a Timeline
    this.timeLine = new Timeline(container, this.items, groups, options);

    this.timeLine.on('rangechanged', this.rangeChange.bind(this));
    this.timeLine.on('doubleClick', this.itemClicked.bind(this));

    this.showDeprecatedEntriesSubscription = this.showDeprecated$.pipe(skip(1)).subscribe((value: any) => {
      this.stateService.setShowDeprecatedEntries(value);
      if (!value) {
        this.items.clear();
      }
      this.loadProgramItems();
    });
  }

  private loadProgramItems(): void {
    const now = dayjs().locale(environment.locale);
    const midnight = dayjs().locale(environment.locale).hour(0).minute(0).second(0);

    if (!this.programSubscription || this.programSubscription.closed) {
      this.programSubscription = this.program$.subscribe((programResponse: any) => {
        if (!programResponse || programResponse.program_list?.length === 0) {
          return;
        }
        this.apiService.isLoadingSubject.set(true);

        const showDeprecatedEntries = this.showDeprecatedEntries();
        const programEntries = programResponse.program_list.flatMap((value: any): ProgramEntryEssential => {
          return {
            id: value.id,
            created_at: value.created_at,
            start_date_time: value.start_date_time,
            end_date_time: value.end_date_time,
            channel_id: value.channel_id,
            is_deprecated: value.is_deprecated,
            title: value.title,
            hash: value.hash,
          };
        });

        const programList: DeepPartial<DataItem[]> = [];

        function getAdditionalTitleInfo(singleProgramEntry: ProgramEntryEssential): string {
          return ' | Created at: ' + dayjs(singleProgramEntry.created_at).locale(environment.locale).format('D.M HH:mm:ss');
        }

        programEntries.forEach((singleProgramEntry: any) => {
          if (!showDeprecatedEntries && singleProgramEntry.is_deprecated) {
            // just ignore them
            return;
          }
          programList.push({
            id: singleProgramEntry.id,
            group: singleProgramEntry.channel_id,
            start: singleProgramEntry.start_date_time,
            end: singleProgramEntry.end_date_time,
            content: singleProgramEntry.title,
            title: singleProgramEntry.title + getAdditionalTitleInfo(singleProgramEntry),
            type: 'range',
            subgroup: 1,
            className: singleProgramEntry.is_deprecated ? 'deprecated-item' : '',
          });
        });
        this.items.getDataSet().update(programList);

        if (showDeprecatedEntries) {
          const deprecatedEntries: DeepPartial<UpdateItem<DataItem, 'id'>[]> = [];
          programEntries.filter((value: any) => value.is_deprecated).forEach((singleProgramEntry: any) => {
            // this is a very expensive loop
            const overlaps = this.items.get({
              filter: item => {
                if (item.group !== singleProgramEntry.channel_id) {
                  return false;
                }
                if (item.id === singleProgramEntry.id) {
                  return false;
                }
                if (item.className !== 'deprecated-item') {
                  return false;
                }
                const t1 = singleProgramEntry.start_date_time;
                const t2 = singleProgramEntry.end_date_time;
                const t3 = item.start as Date;
                const t4 = item.end as Date;

                if ((t1 <= t3 && t2 <= t3)
                  || (t1 > t4)
                  || (t2 === t3)
                  || (t1 === t4)
                ) {
                  return false;
                }
                // entries could overlap in 9 ways:
                if ((t1 === t3 && t2 === t4)
                  || (t1 === t3 && t2 < t4)
                  || (t1 === t3 && t2 > t4)
                  || (t1 > t3 && t2 === t4)
                  || (t1 < t3 && t2 === t4)
                  || (t1 > t3 && t2 < t4)
                  || (t1 < t3 && t2 > t4)
                  || (t1 > t3 && t2 > t4)
                  || (t1 < t3 && t2 < t4)
                ) {
                  return true;
                }
                return false;
              }
            }).sort((a, b) => a.id < b.id ? 1 : -1);

            // this mechanism tries to find direct neighbours to exclude them from subgroup calculation
            const excludedOverlaps: Set<IdType> = new Set<IdType>();
            overlaps.forEach(singleItem => {
              overlaps.forEach(otherItem => {
                if (singleItem === otherItem) {
                  return;
                }
                if (singleItem.end === otherItem.start) {
                  excludedOverlaps.add(singleItem.id);
                  return;
                }
              });
            });

            let subgroupID = 2;
            if (overlaps.length > 0) {
              const affectedIDs = overlaps
                .filter(item => !excludedOverlaps.has(item.id))
                .flatMap(value => value.id);
              affectedIDs.push(singleProgramEntry.id);
              const newIndex = affectedIDs.sort((a, b) => {
                if (a === b) {
                  return 0;
                }
                return a < b ? 1 : -1;
              }).findIndex(value => value === singleProgramEntry.id);
              subgroupID += newIndex;
            }

            deprecatedEntries.push({
              id: singleProgramEntry.id,
              group: singleProgramEntry.channel_id,
              start: singleProgramEntry.start_date_time,
              end: singleProgramEntry.end_date_time,
              content: singleProgramEntry.title,
              title: singleProgramEntry.title + getAdditionalTitleInfo(singleProgramEntry),
              type: 'range',
              subgroup: subgroupID,
              className: 'deprecated-item'
            });
          });
          this.items.getDataSet().updateOnly(deprecatedEntries);
        }

        setTimeout(() => {
          this.apiService.isLoadingSubject.set(false);
        }, 500);
      });
    }

    let range = this.timeLine?.getWindow();
    let currentTlTime;
    if (range) {
      currentTlTime = dayjs(range.start.valueOf()).locale(environment.locale);
    } else {
      currentTlTime = now;
    }

    // load yesterday's program if we are just after midnight to show enough items in the timeline
    const minuteDiff = now.diff(midnight, 'minute', false);
    this.apiService.fetchProgramForDay(currentTlTime.toDate());
    if (minuteDiff < 180) {
      this.apiService.fetchProgramForDay(now.clone().subtract(1, 'day').toDate());
    }
  }

  zoomIn(): void {
    this.timeLine?.zoomIn(0.25);
  }

  zoomOut(): void {
    this.timeLine?.zoomOut(0.25);
  }

  moveLeft(): void {
    this.move(0.25);
  }

  moveRight(): void {
    this.move(-0.25);
  }

  move(percentage: number): void {
    if (!this.timeLine) {
      return;
    }
    const range: TimelineWindow = this.timeLine.getWindow();
    const interval: number = range.end.valueOf() - range.start.valueOf();

    this.timeLine.setWindow(
      range.start.valueOf() - interval * percentage,
      range.end.valueOf() - interval * percentage
    );
  }

  moveToNow(): void {
    this.dateTimePickrInstance?.setDate(dayjs().locale(environment.locale).format(), false);
    this.dateTimePickrInstance?._debouncedChange();
  }

  private rangeChange(e: Event): void {
    if (this.timeLine === undefined) {
      return;
    }
    const rangeStart = this.timeLine?.getWindow().start;
    const rangeEnd = this.timeLine?.getWindow().end;

    if (!rangeStart || !rangeEnd) {
      return;
    }

    this.apiService.fetchProgramForDay(new Date(rangeStart.getFullYear(), rangeStart.getMonth(), rangeStart.getDate()));
    if (rangeStart.getDay() != rangeEnd.getDay()) {
      this.apiService.fetchProgramForDay(new Date(rangeEnd.getFullYear(), rangeEnd.getMonth(), rangeEnd.getDate()));
    }
  }

  itemClicked(e: TimelineEventPropertiesResult): void {
    if (e.item) {
      const clickedEntryId: IdType | null = e.item;
      if (!clickedEntryId) {
        return;
      }
      this.isModalOpen = true;
      this.isEntryLoading = true;
      this.currentProgramEntry = undefined;

      if (this.loadingSubscription) {
        this.loadingSubscription.unsubscribe();
      }
      this.loadingSubscription = this.apiService.entry(clickedEntryId).subscribe({
        next: (value: ProgramEntry) => {
          this.isEntryLoading = false;
          this.currentProgramEntry = value;
        },
        error: () => {
          this.isEntryLoading = false;
        }
      });
    }
  }

  closeModal(): void {
    this.isModalOpen = false;
    this.isEntryLoading = false;
    if (this.loadingSubscription) {
      this.loadingSubscription.unsubscribe();
    }
  }

  @HostListener('document:keyup', ['$event'])
  handleKeyboardEvent(event: KeyboardEvent): void {
    // @ts-ignore
    if (event.target?.nodeName?.toUpperCase() === 'INPUT') {
      // ignore key events on input elements
      return;
    }

    if (event.key === 'Escape') {
      this.closeModal();
    }
    if (event.key === 'r' || event.key === 'ArrowRight') {
      this.moveRight();
    }
    if (event.key === 'l' || event.key === 'ArrowLeft') {
      this.moveLeft();
    }
    if (event.key === 'i') {
      this.zoomIn();
    }
    if (event.key === 'o') {
      this.zoomOut();
    }
  }
}
